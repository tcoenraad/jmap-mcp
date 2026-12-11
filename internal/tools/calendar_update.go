package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/mail"
	"sort"
	"strings"

	"github.com/mikluko/jmap"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
)

func (s *Server) registerChangeEvents() {
	mcp.AddTool(s.Server, &mcp.Tool{
		Name: "update_event",
		Description: "Change an event, or one occurrence of a recurring event by its occurrence id: title, times, all-day, " +
			"location, description, reminder, repetition, and invite or uninvite people. " +
			"Or answer an invitation with reply (accepted, tentative, declined). " +
			"When the server will email anyone (participants, invitees or the organizer), the user confirms it first. " +
			"Only the organizer can change an event with other participants.",
		Annotations: &mcp.ToolAnnotations{Title: "Update calendar event", DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, handler(s.updateEvent))

	mcp.AddTool(s.Server, &mcp.Tool{
		Name: "delete_events",
		Description: "Delete events. An occurrence id removes only that occurrence, an event id the whole series. " +
			"For events with other participants the server emails them, a cancellation when the user organizes it or a decline to the organizer, " +
			"and the user confirms that first.",
		Annotations: &mcp.ToolAnnotations{Title: "Delete calendar events", DestructiveHint: ptr(true), OpenWorldHint: ptr(true)},
	}, handler(s.deleteEvents))
}

// eventState is what the change tools need to know about an existing event or occurrence.
type eventState struct {
	ID           string
	BaseEventID  string
	RecurrenceID string
	Title        string
	Start        string
	TimeZone     string
	Duration     string
	AllDay       bool
	Recurring    bool
	UTCStart     string
	Organizer    string // address without mailto:, empty when the event has no organizer
	// Participants maps participant keys to their address.
	Participants map[string]string
	Statuses     map[string]string
}

var eventStateProperties = []string{
	"id", "baseEventId", "recurrenceId", "title", "start", "timeZone", "duration", "showWithoutTime", "utcStart",
	"recurrenceRule", "recurrenceRules", "participants", "organizerCalendarAddress",
}

func parseEventState(raw map[string]json.RawMessage) *eventState {
	var e struct {
		ID              string  `json:"id"`
		BaseEventID     *string `json:"baseEventId"`
		RecurrenceID    *string `json:"recurrenceId"`
		Title           string  `json:"title"`
		Start           string  `json:"start"`
		TimeZone        *string `json:"timeZone"`
		Duration        string  `json:"duration"`
		ShowWithoutTime bool    `json:"showWithoutTime"`
		UTCStart        string  `json:"utcStart"`
		Organizer       string  `json:"organizerCalendarAddress"`
		Participants    map[string]struct {
			Email               string            `json:"email"`
			CalendarAddress     string            `json:"calendarAddress"`
			SendTo              map[string]string `json:"sendTo"`
			ParticipationStatus string            `json:"participationStatus"`
		} `json:"participants"`
	}
	b, _ := json.Marshal(raw)
	_ = json.Unmarshal(b, &e)
	st := &eventState{
		ID: e.ID, BaseEventID: deref(e.BaseEventID), RecurrenceID: deref(e.RecurrenceID), Title: e.Title, Start: e.Start, TimeZone: deref(e.TimeZone),
		Duration: e.Duration, AllDay: e.ShowWithoutTime, UTCStart: e.UTCStart, Organizer: address(e.Organizer),
		Recurring:    present(raw["recurrenceRule"]) || present(raw["recurrenceRules"]),
		Participants: map[string]string{}, Statuses: map[string]string{},
	}
	for k, p := range e.Participants {
		a := p.CalendarAddress
		if a == "" {
			a = p.SendTo["imip"]
		}
		if a == "" {
			a = p.Email
		}
		st.Participants[k] = address(a)
		st.Statuses[k] = p.ParticipationStatus
	}
	return st
}

// address lowercases an email or calendar address and drops the mailto: scheme.
func address(a string) string {
	a = strings.TrimSpace(a)
	if len(a) > 7 && strings.EqualFold(a[:7], "mailto:") {
		a = a[7:]
	}
	return strings.ToLower(a)
}

// describe names an event for a confirmation: its title and start.
func (st *eventState) describe() string {
	when := strings.Replace(st.Start, "T", " ", 1)
	if st.AllDay {
		when = strings.SplitN(st.Start, "T", 2)[0]
	} else if len(when) >= 16 {
		when = when[:16]
	}
	if st.TimeZone != "" && !st.AllDay {
		when += " " + st.TimeZone
	}
	title := st.Title
	if title == "" {
		title = "(no title)"
	}
	if st.BaseEventID != "" {
		return fmt.Sprintf("%q on %s (this occurrence only)", title, when)
	}
	if st.Recurring {
		return fmt.Sprintf("%q from %s (every occurrence)", title, when)
	}
	return fmt.Sprintf("%q on %s", title, when)
}

// myIdentities are the user's own calendar addresses; me is the default one, used as organizer.
type myIdentities struct {
	addrs map[string]bool
	me    *jmapc.ParticipantIdentity
}

func newIdentities(list []*jmapc.ParticipantIdentity, accountEmail string) *myIdentities {
	ids := &myIdentities{addrs: map[string]bool{address(accountEmail): true}}
	for _, p := range list {
		ids.addrs[address(p.CalendarAddress)] = true
		if ids.me == nil || p.IsDefault {
			ids.me = p
		}
	}
	if ids.me == nil {
		ids.me = &jmapc.ParticipantIdentity{CalendarAddress: "mailto:" + accountEmail}
	}
	return ids
}

func (ids *myIdentities) mine(a string) bool { return a != "" && ids.addrs[a] }

// others lists the participants of st that are not the user, sorted.
func (ids *myIdentities) others(st *eventState) []string {
	var out []string
	for _, a := range st.Participants {
		if a != "" && !ids.mine(a) {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return slicesCompact(out)
}

func (ids *myIdentities) organizes(st *eventState) bool {
	return st.Organizer == "" || ids.mine(st.Organizer)
}

func slicesCompact(s []string) []string {
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// parseInvitees checks email addresses and returns them lowercased, without duplicates.
func parseInvitees(list []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, raw := range list {
		a, err := mail.ParseAddress(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("invalid email address %q", raw)
		}
		addr := strings.ToLower(a.Address)
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	return out, nil
}

// participantKey derives a stable participant id from an address, so new invitees never take the key of an
// existing participant (keys chosen by the server or another client look different).
func participantKey(addr string) string {
	sum := sha256.Sum256([]byte(address(addr)))
	return "p-" + hex.EncodeToString(sum[:8])
}

func inviteeParticipant(addr string) map[string]any {
	return map[string]any{
		"@type": "Participant", "calendarAddress": "mailto:" + addr,
		"roles": map[string]bool{"attendee": true}, "participationStatus": "needs-action", "expectReply": true,
	}
}

func organizerParticipant(me *jmapc.ParticipantIdentity) map[string]any {
	p := map[string]any{
		"@type": "Participant", "calendarAddress": me.CalendarAddress,
		"roles": map[string]bool{"owner": true, "attendee": true}, "participationStatus": "accepted",
	}
	if me.Name != "" && !strings.Contains(me.Name, "@") {
		p["name"] = me.Name
	}
	return p
}

// identities fetches the user's calendar addresses.
func (cc *calendarContext) identities(ctx context.Context) (*myIdentities, error) {
	r := &jmap.Request{}
	pid := r.Invoke(&jmapc.ParticipantIdentityGet{Account: cc.id})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	var list []*jmapc.ParticipantIdentity
	if p, err := jmapc.Result[*jmapc.ParticipantIdentityGetResponse](resp, pid); err == nil {
		list = p.List
	}
	return newIdentities(list, cc.acct.Email), nil
}

// loadEvents fetches events, the calendars and the user's identities in one request.
func (cc *calendarContext) loadEvents(ctx context.Context, ids []string) ([]*eventState, []*jmapc.Calendar, *myIdentities, error) {
	r := &jmap.Request{}
	jids := make([]jmap.ID, len(ids))
	for i, id := range ids {
		jids[i] = jmap.ID(id)
	}
	gid := r.Invoke(&jmapc.CalendarEventGet{Account: cc.id, IDs: jids, Properties: eventStateProperties})
	cid := r.Invoke(&jmapc.CalendarGet{Account: cc.id})
	pid := r.Invoke(&jmapc.ParticipantIdentityGet{Account: cc.id})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, nil, nil, err
	}
	g, err := jmapc.Result[*jmapc.CalendarEventGetResponse](resp, gid)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(g.NotFound) > 0 {
		return nil, nil, nil, fmt.Errorf("event %s not found", g.NotFound[0])
	}
	cals, err := calendarList(resp, cid)
	if err != nil {
		return nil, nil, nil, err
	}
	var idList []*jmapc.ParticipantIdentity
	if p, err := jmapc.Result[*jmapc.ParticipantIdentityGetResponse](resp, pid); err == nil {
		idList = p.List
	}
	byID := map[string]*eventState{}
	for _, raw := range g.List {
		st := parseEventState(raw)
		byID[st.ID] = st
	}
	out := make([]*eventState, 0, len(ids))
	for _, id := range ids {
		st := byID[id]
		if st == nil {
			return nil, nil, nil, fmt.Errorf("event %s not found", id)
		}
		out = append(out, st)
	}
	return out, cals, newIdentities(idList, cc.acct.Email), nil
}

type updateEventInput struct {
	Account         string    `json:"account,omitempty" jsonschema:"email address of the connected account to use; defaults to the default account"`
	ID              string    `json:"id" jsonschema:"event id (whole series), or occurrence id to change only that occurrence"`
	Scope           string    `json:"scope,omitempty" jsonschema:"with an occurrence id: this (default) or this_and_following, which ends the series before it and starts a new series with the change"`
	Title           *string   `json:"title,omitempty" jsonschema:"new title"`
	Start           string    `json:"start,omitempty" jsonschema:"new start, as in create_event; the duration is kept unless end or duration is given"`
	End             string    `json:"end,omitempty" jsonschema:"new end, as in create_event"`
	Duration        string    `json:"duration,omitempty" jsonschema:"new ISO 8601 duration instead of end"`
	AllDay          *bool     `json:"all_day,omitempty" jsonschema:"make the event all-day or timed; needs start"`
	TimeZone        string    `json:"time_zone,omitempty" jsonschema:"IANA time zone of start and end; alone it keeps the clock time in the new zone"`
	Location        *string   `json:"location,omitempty" jsonschema:"new place; empty string removes it"`
	Description     *string   `json:"description,omitempty" jsonschema:"new notes; empty string removes them"`
	ReminderMinutes *int      `json:"reminder_minutes,omitempty" jsonschema:"remind this many minutes before the start; -1 removes the reminders"`
	Repeat          string    `json:"repeat,omitempty" jsonschema:"daily, weekly, monthly or yearly to set the repetition, none to remove it; not on an occurrence"`
	RepeatInterval  int       `json:"repeat_interval,omitempty" jsonschema:"with repeat: every n days, weeks, months or years"`
	RepeatCount     int       `json:"repeat_count,omitempty" jsonschema:"with repeat: number of occurrences"`
	RepeatUntil     string    `json:"repeat_until,omitempty" jsonschema:"with repeat: last day (YYYY-MM-DD), included"`
	ShowAs          string    `json:"show_as,omitempty" jsonschema:"busy, free or tentative"`
	Categories      *[]string `json:"categories,omitempty" jsonschema:"replace the categories; an empty list removes them"`
	Private         *bool     `json:"private,omitempty" jsonschema:"true to mark the event private, false to make it normal again"`
	Invite          []string  `json:"invite,omitempty" jsonschema:"email addresses to invite; the server emails them an invitation"`
	Uninvite        []string  `json:"uninvite,omitempty" jsonschema:"email addresses to remove; the server emails them a cancellation"`
	Reply           string    `json:"reply,omitempty" jsonschema:"answer an invitation: accepted, tentative or declined; emails the organizer; not with other changes"`
	ReplyComment    string    `json:"reply_comment,omitempty" jsonschema:"with reply: a note for the organizer, e.g. to propose another time"`
	Confirm         bool      `json:"confirm,omitempty" jsonschema:"when the change emails anyone, only if the client cannot ask the user itself: set it after the user explicitly approved it"`
}

func (in *updateEventInput) changesEvent() bool {
	return in.Title != nil || in.Start != "" || in.End != "" || in.Duration != "" || in.AllDay != nil || in.TimeZone != "" ||
		in.Location != nil || in.Description != nil || in.ReminderMinutes != nil || in.Repeat != "" ||
		in.RepeatInterval != 0 || in.RepeatCount != 0 || in.RepeatUntil != "" || len(in.Invite) > 0 || len(in.Uninvite) > 0 ||
		in.ShowAs != "" || in.Categories != nil || in.Private != nil
}

func (s *Server) updateEvent(ctx context.Context, req *mcp.CallToolRequest, in updateEventInput) (*mcp.CallToolResult, error) {
	if in.ID == "" {
		return nil, errors.New("id is required")
	}
	if in.ReplyComment != "" && in.Reply == "" {
		return nil, errors.New("reply_comment needs reply")
	}
	if in.Reply != "" && in.changesEvent() {
		return nil, errors.New("reply answers an invitation and cannot be combined with other changes")
	}
	if in.Reply == "" && !in.changesEvent() {
		return nil, errors.New("nothing to change: give the fields to change, or reply")
	}
	d := newDialog(req)
	cc, res, err := s.calendars(ctx, d, in.Account)
	if err != nil || res != nil {
		return res, err
	}
	states, cals, ids, err := cc.loadEvents(ctx, []string{in.ID})
	if err != nil {
		return nil, err
	}
	st := states[0]
	switch strings.ToLower(in.Scope) {
	case "", "this":
	case "this_and_following", "following":
		return s.splitSeries(ctx, d, cc, st, ids, cals, &in)
	default:
		return nil, fmt.Errorf("invalid scope %q: use this or this_and_following", in.Scope)
	}
	return s.applyUpdate(ctx, d, cc, st, ids, cals, &in)
}

// applyUpdate changes one event, series or occurrence, or replies to it.
func (s *Server) applyUpdate(ctx context.Context, d *dialog, cc *calendarContext, st *eventState, ids *myIdentities, cals []*jmapc.Calendar, in *updateEventInput) (*mcp.CallToolResult, error) {
	var err error
	var patch map[string]any
	var lines, notify []string
	if in.Reply != "" {
		patch, lines, notify, err = replyPatch(st, ids, in.Reply, in.ReplyComment)
	} else {
		patch, lines, notify, err = changePatch(st, ids, in)
	}
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("Change the event %s in %s?\n%s", st.describe(), cc.acct.Email, strings.Join(lines, "\n"))
	if len(notify) > 0 {
		msg += "\nThe server emails this to: " + strings.Join(notify, ", ")
	}
	if len(notify) > 0 {
		if res, err := s.confirmOutgoing(ctx, d, "confirm_update_event", msg, in.Confirm, "Emailing event changes"); err != nil || res != nil {
			return res, err
		}
	}

	r := &jmap.Request{}
	sid := r.Invoke(&jmapc.CalendarEventSet{Account: cc.id, Update: map[jmap.ID]map[string]any{jmap.ID(st.ID): patch}, SendSchedulingMessages: len(notify) > 0})
	gid := r.Invoke(&jmapc.CalendarEventGet{Account: cc.id, IDs: []jmap.ID{jmap.ID(st.ID)}, Properties: eventSummaryProperties})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	set, err := jmapc.Result[*jmapc.CalendarEventSetResponse](resp, sid)
	if err != nil {
		return nil, err
	}
	if err := jmapc.SetErrors(set.NotUpdated); err != nil {
		return nil, err
	}
	out := map[string]any{"id": st.ID, "updated": true}
	if len(notify) > 0 {
		out["emailed"] = notify
	}
	if g, err := jmapc.Result[*jmapc.CalendarEventGetResponse](resp, gid); err == nil && len(g.List) > 0 {
		out["event"] = newEventView(g.List[0], calendarNames(cals))
	}
	return text(out), nil
}

var replies = map[string]string{"accepted": "accepted", "accept": "accepted", "yes": "accepted",
	"tentative": "tentative", "maybe": "tentative", "declined": "declined", "decline": "declined", "no": "declined"}

func replyPatch(st *eventState, ids *myIdentities, reply, comment string) (map[string]any, []string, []string, error) {
	status, ok := replies[strings.ToLower(reply)]
	if !ok {
		return nil, nil, nil, fmt.Errorf("invalid reply %q: use accepted, tentative or declined", reply)
	}
	if ids.organizes(st) {
		return nil, nil, nil, errors.New("this is the user's own event, not an invitation: there is nobody to reply to")
	}
	keys := make([]string, 0, len(st.Participants))
	for k := range st.Participants {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if ids.mine(st.Participants[k]) {
			lines := []string{fmt.Sprintf("Reply: %s (was %s)", status, orNone(st.Statuses[k]))}
			patch := map[string]any{"participants/" + k + "/participationStatus": status}
			if c := strings.TrimSpace(comment); c != "" {
				patch["participants/"+k+"/participationComment"] = c
				lines = append(lines, "Comment: "+c)
			}
			return patch, lines, []string{st.Organizer + " (organizer)"}, nil
		}
	}
	return nil, nil, nil, errors.New("the user is not among the participants of this event")
}

func changePatch(st *eventState, ids *myIdentities, in *updateEventInput) (map[string]any, []string, []string, error) {
	organizer := ids.organizes(st)
	before := ids.others(st)
	if len(before) > 0 && !organizer {
		return nil, nil, nil, fmt.Errorf("only the organizer %s can change this event; use reply to answer the invitation", st.Organizer)
	}
	occurrence := st.BaseEventID != ""
	if occurrence && (in.Repeat != "" || len(in.Invite) > 0 || len(in.Uninvite) > 0) {
		return nil, nil, nil, fmt.Errorf("repetition and participants apply to the whole series: use the event id %s", st.BaseEventID)
	}
	patch := map[string]any{}
	var lines []string

	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			return nil, nil, nil, errors.New("the title cannot be empty")
		}
		patch["title"] = t
		lines = append(lines, "Title: "+t)
	}
	if in.Start != "" || in.End != "" || in.Duration != "" || in.AllDay != nil || in.TimeZone != "" {
		times, line, err := mergedTimes(st, in)
		if err != nil {
			return nil, nil, nil, err
		}
		for k, v := range times {
			patch[k] = v
		}
		lines = append(lines, line)
	}
	if in.ShowAs != "" || in.Categories != nil || in.Private != nil {
		var cats []string
		if in.Categories != nil {
			cats = *in.Categories
			if cats == nil {
				cats = []string{}
			}
		}
		app := map[string]any{}
		if err := addAppearance(app, &lines, in.ShowAs, cats, in.Private != nil && *in.Private); err != nil {
			return nil, nil, nil, err
		}
		if in.Categories == nil {
			delete(app, "keywords")
			if n := len(lines); n > 0 && strings.HasPrefix(lines[n-1], "Categories:") {
				lines = lines[:n-1]
			}
		}
		if in.Private != nil && !*in.Private {
			app["privacy"] = "public"
			lines = append(lines, "Private: no")
		}
		maps.Copy(patch, app)
	}
	if in.Location != nil {
		if l := strings.TrimSpace(*in.Location); l == "" {
			patch["locations"] = nil
			lines = append(lines, "Location: removed")
		} else {
			patch["locations"] = map[string]any{"1": map[string]any{"@type": "Location", "name": l}}
			lines = append(lines, "Location: "+l)
		}
	}
	if in.Description != nil {
		desc := strings.TrimSpace(*in.Description)
		patch["description"] = desc
		lines = append(lines, "Description: "+orNone(desc))
	}
	if m := in.ReminderMinutes; m != nil {
		switch {
		case *m == -1:
			patch["alerts"] = nil
			lines = append(lines, "Reminders: removed")
		case *m < 0 || *m > 4*7*24*60:
			return nil, nil, nil, errors.New("reminder_minutes must be between 0 and 40320 (four weeks), or -1 to remove")
		default:
			patch["alerts"] = reminderAlert(*m)
			lines = append(lines, fmt.Sprintf("Reminder: %d minutes before", *m))
		}
	}
	if in.Repeat != "" || in.RepeatInterval != 0 || in.RepeatCount != 0 || in.RepeatUntil != "" {
		if strings.EqualFold(in.Repeat, "none") {
			patch["recurrenceRule"] = nil
			lines = append(lines, "Repeats: no longer")
		} else {
			ev := &newEvent{js: map[string]any{}}
			if err := addRepeat(ev, createEventInput{Repeat: in.Repeat, RepeatInterval: in.RepeatInterval, RepeatCount: in.RepeatCount, RepeatUntil: in.RepeatUntil}); err != nil {
				return nil, nil, nil, err
			}
			patch["recurrenceRule"] = ev.js["recurrenceRule"]
			lines = append(lines, ev.lines...)
		}
	}

	notifySet := map[string]bool{}
	for _, a := range before {
		notifySet[a] = true
	}
	invite, err := parseInvitees(in.Invite)
	if err != nil {
		return nil, nil, nil, err
	}
	uninvite, err := parseInvitees(in.Uninvite)
	if err != nil {
		return nil, nil, nil, err
	}
	existing := map[string]string{}
	for k, a := range st.Participants {
		existing[a] = k
	}
	var added []string
	for _, a := range invite {
		if ids.mine(a) {
			return nil, nil, nil, fmt.Errorf("%s is the user's own address", a)
		}
		if _, ok := existing[a]; ok {
			continue
		}
		key := participantKey(a)
		if _, taken := st.Participants[key]; taken {
			return nil, nil, nil, fmt.Errorf("participant key collision for %s", a)
		}
		patch["participants/"+key] = inviteeParticipant(a)
		added = append(added, a)
		notifySet[a] = true
	}
	if len(added) > 0 {
		lines = append(lines, "Invite: "+strings.Join(added, ", "))
		if len(st.Participants) == 0 {
			patch["participants/"+participantKey(ids.me.CalendarAddress)] = organizerParticipant(ids.me)
			patch["organizerCalendarAddress"] = ids.me.CalendarAddress
		}
	}
	var removed []string
	for _, a := range uninvite {
		k, ok := existing[a]
		if !ok {
			return nil, nil, nil, fmt.Errorf("%s is not a participant of this event", a)
		}
		if ids.mine(a) {
			return nil, nil, nil, errors.New("the user cannot uninvite themselves; delete the event instead")
		}
		patch["participants/"+k] = nil
		removed = append(removed, a)
	}
	if len(removed) > 0 {
		lines = append(lines, "Uninvite: "+strings.Join(removed, ", "))
	}
	if len(patch) == 0 {
		return nil, nil, nil, errors.New("nothing to change: the people to invite are already participants")
	}
	notify := make([]string, 0, len(notifySet))
	for a := range notifySet {
		notify = append(notify, a)
	}
	sort.Strings(notify)
	return patch, lines, notify, nil
}

// mergedTimes recomputes start and duration from the changed fields and the current values.
func mergedTimes(st *eventState, in *updateEventInput) (map[string]any, string, error) {
	allDay := st.AllDay
	if in.AllDay != nil {
		allDay = *in.AllDay
		if allDay != st.AllDay && in.Start == "" {
			return nil, "", errors.New("changing all_day needs start")
		}
	}
	c := createEventInput{Title: st.Title, Start: in.Start, End: in.End, Duration: in.Duration, AllDay: allDay, TimeZone: in.TimeZone}
	if c.Start == "" {
		c.Start = st.Start
		if allDay {
			c.Start = strings.SplitN(st.Start, "T", 2)[0]
		}
	}
	if c.TimeZone == "" && !allDay {
		c.TimeZone = st.TimeZone
	}
	if c.End == "" && c.Duration == "" && allDay == st.AllDay {
		c.Duration = st.Duration
	}
	ev := &newEvent{js: map[string]any{}}
	if err := eventTimes(ev, c, ""); err != nil {
		return nil, "", err
	}
	out := map[string]any{"start": ev.js["start"], "duration": ev.js["duration"]}
	if allDay {
		out["showWithoutTime"] = true
		out["timeZone"] = nil
	} else {
		out["showWithoutTime"] = false
		out["timeZone"] = ev.js["timeZone"]
	}
	return out, ev.lines[0], nil
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

type deleteEventsInput struct {
	Account string   `json:"account,omitempty" jsonschema:"email address of the connected account to use; defaults to the default account"`
	IDs     []string `json:"ids" jsonschema:"event ids (whole series) or occurrence ids (only that occurrence), at most 50"`
	Confirm bool     `json:"confirm,omitempty" jsonschema:"when the deletion emails anyone, only if the client cannot ask the user itself: set it after the user explicitly approved it"`
}

func (s *Server) deleteEvents(ctx context.Context, req *mcp.CallToolRequest, in deleteEventsInput) (*mcp.CallToolResult, error) {
	if len(in.IDs) == 0 || len(in.IDs) > 50 {
		return nil, errors.New("give between 1 and 50 event ids")
	}
	d := newDialog(req)
	cc, res, err := s.calendars(ctx, d, in.Account)
	if err != nil || res != nil {
		return res, err
	}
	states, _, ids, err := cc.loadEvents(ctx, in.IDs)
	if err != nil {
		return nil, err
	}
	var lines, notify []string
	for _, st := range states {
		line := "- " + st.describe()
		if others := ids.others(st); len(others) > 0 {
			if ids.organizes(st) {
				line += "; cancellation emailed to " + strings.Join(others, ", ")
				notify = append(notify, others...)
			} else {
				line += "; decline emailed to the organizer " + st.Organizer
				notify = append(notify, st.Organizer)
			}
		}
		lines = append(lines, line)
	}
	msg := fmt.Sprintf("Delete from %s? This cannot be undone.\n%s", cc.acct.Email, strings.Join(lines, "\n"))
	if len(notify) > 0 {
		if res, err := s.confirmOutgoing(ctx, d, "confirm_delete_events", msg, in.Confirm, "Emailing cancellations or declines"); err != nil || res != nil {
			return res, err
		}
	}
	destroy := make([]jmap.ID, len(in.IDs))
	for i, id := range in.IDs {
		destroy[i] = jmap.ID(id)
	}
	r := &jmap.Request{}
	sid := r.Invoke(&jmapc.CalendarEventSet{Account: cc.id, Destroy: destroy, SendSchedulingMessages: len(notify) > 0})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	set, err := jmapc.Result[*jmapc.CalendarEventSetResponse](resp, sid)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"deleted": set.Destroyed}
	if len(notify) > 0 {
		sort.Strings(notify)
		out["emailed"] = slicesCompact(notify)
	}
	if err := jmapc.SetErrors(set.NotDestroyed); err != nil {
		out["errors"] = err.Error()
	}
	return text(out), nil
}
