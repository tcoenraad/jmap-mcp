package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/mikluko/jmap"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
)

// splitSeries applies a change to an occurrence and every later one, as mail apps do: the series ends before
// the occurrence, and a new series with the change starts there.
func (s *Server) splitSeries(ctx context.Context, d *dialog, cc *calendarContext, occ *eventState, ids *myIdentities, cals []*jmapc.Calendar, in *updateEventInput) (*mcp.CallToolResult, error) {
	if occ.BaseEventID == "" || occ.RecurrenceID == "" {
		return nil, errors.New("scope this_and_following needs the id of an occurrence, as returned by search_events")
	}
	if in.Reply != "" {
		return nil, errors.New("reply applies to the whole invitation; use the event id without scope")
	}
	base, err := cc.rawEvent(ctx, occ.BaseEventID)
	if err != nil {
		return nil, err
	}
	baseState := parseEventState(rawOf(base))
	if baseState.Start == occ.RecurrenceID {
		// The first occurrence: the change applies to the whole series.
		return s.applyUpdate(ctx, d, cc, baseState, ids, cals, in)
	}
	rule, _ := base["recurrenceRule"].(map[string]any)
	if rule == nil {
		return nil, errors.New("the series has no recurrence rule this tool can split")
	}

	baseRule := maps.Clone(rule)
	newRule := maps.Clone(rule)
	if c, ok := rule["count"].(float64); ok {
		before, err := cc.occurrencesBefore(ctx, baseState, occ.RecurrenceID)
		if err != nil {
			return nil, err
		}
		if before <= 0 || before >= int(c) {
			return nil, errors.New("could not count the occurrences before this one")
		}
		baseRule["count"] = before
		newRule["count"] = int(c) - before
	} else {
		t, err := time.Parse("2006-01-02T15:04:05", occ.RecurrenceID)
		if err != nil {
			return nil, fmt.Errorf("unexpected recurrence id %q", occ.RecurrenceID)
		}
		baseRule["until"] = t.Add(-time.Second).Format("2006-01-02T15:04:05")
	}

	// The new series: a copy of the base starting at this occurrence, keeping the exceptions from here on.
	series := maps.Clone(base)
	for _, k := range []string{"id", "uid", "created", "updated", "sequence", "isOrigin", "utcStart", "utcEnd", "baseEventId", "recurrenceId", "recurrenceIdTimeZone"} {
		delete(series, k)
	}
	series["start"] = occ.RecurrenceID
	series["recurrenceRule"] = newRule
	baseOverrides := map[string]any{}
	if ov, ok := base["recurrenceOverrides"].(map[string]any); ok {
		later := map[string]any{}
		for k, v := range ov {
			if k >= occ.RecurrenceID {
				later[k] = v
			} else {
				baseOverrides[k] = v
			}
		}
		series["recurrenceOverrides"] = later
		if len(later) == 0 {
			delete(series, "recurrenceOverrides")
		}
	}

	newState := *baseState
	newState.ID, newState.BaseEventID, newState.Start = "", "", occ.RecurrenceID
	patch, lines, notify, err := changePatch(&newState, ids, in)
	if err != nil {
		return nil, err
	}
	if err := applyPatch(series, patch); err != nil {
		return nil, err
	}

	msg := fmt.Sprintf("Change %q from %s onwards (this and every following occurrence) in %s?\n%s",
		baseState.Title, strings.Replace(occ.RecurrenceID, "T", " ", 1)[:16], cc.acct.Email, strings.Join(lines, "\n"))
	if len(notify) > 0 {
		msg += "\nThe server emails this to: " + strings.Join(notify, ", ")
		if res, err := s.confirmOutgoing(ctx, d, "confirm_update_event", msg, in.Confirm, "Emailing event changes"); err != nil || res != nil {
			return res, err
		}
	}

	basePatch := map[string]any{"recurrenceRule": baseRule}
	if _, ok := base["recurrenceOverrides"]; ok {
		basePatch["recurrenceOverrides"] = baseOverrides
	}
	r := &jmap.Request{}
	sid := r.Invoke(&jmapc.CalendarEventSet{Account: cc.id, SendSchedulingMessages: len(notify) > 0,
		Update: map[jmap.ID]map[string]any{jmap.ID(baseState.ID): basePatch},
		Create: map[jmap.ID]map[string]any{"following": series}})
	gid := r.Invoke(&jmapc.CalendarEventGet{Account: cc.id, IDsRef: &jmap.ResultReference{ResultOf: sid, Name: "CalendarEvent/set", Path: "/created/following/id"},
		Properties: eventSummaryProperties})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	set, err := jmapc.Result[*jmapc.CalendarEventSetResponse](resp, sid)
	if err != nil {
		return nil, err
	}
	if err := jmapc.SetErrors(set.NotCreated, set.NotUpdated); err != nil {
		return nil, err
	}
	out := map[string]any{"ended_series": baseState.ID, "updated": true}
	if c := set.Created["following"]; c != nil {
		out["id"] = c.ID
	}
	if len(notify) > 0 {
		out["emailed"] = notify
	}
	if g, err := jmapc.Result[*jmapc.CalendarEventGetResponse](resp, gid); err == nil && len(g.List) > 0 {
		out["event"] = newEventView(g.List[0], calendarNames(cals))
	}
	return text(out), nil
}

// rawEvent returns an event with the properties the server stores.
func (cc *calendarContext) rawEvent(ctx context.Context, id string) (map[string]any, error) {
	r := &jmap.Request{}
	gid := r.Invoke(&jmapc.CalendarEventGet{Account: cc.id, IDs: []jmap.ID{jmap.ID(id)}})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	g, err := jmapc.Result[*jmapc.CalendarEventGetResponse](resp, gid)
	if err != nil {
		return nil, err
	}
	if len(g.List) == 0 {
		return nil, fmt.Errorf("event %s not found", id)
	}
	b, _ := json.Marshal(g.List[0])
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// occurrencesBefore counts the occurrences of a series that start before recurrenceID.
func (cc *calendarContext) occurrencesBefore(ctx context.Context, base *eventState, recurrenceID string) (int, error) {
	r := &jmap.Request{}
	qid := r.Invoke(&jmapc.CalendarEventQuery{Account: cc.id, ExpandRecurrences: true, TimeZone: base.TimeZone, Limit: 1000,
		Filter: &jmapc.CalendarEventFilter{After: base.Start, Before: recurrenceID}})
	gid := r.Invoke(&jmapc.CalendarEventGet{Account: cc.id, IDsRef: &jmap.ResultReference{ResultOf: qid, Name: "CalendarEvent/query", Path: "/ids"},
		Properties: []string{"id", "baseEventId"}})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return 0, err
	}
	g, err := jmapc.Result[*jmapc.CalendarEventGetResponse](resp, gid)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, raw := range g.List {
		st := parseEventState(raw)
		if st.BaseEventID == base.ID || st.ID == base.ID {
			n++
		}
	}
	return n, nil
}

func rawOf(m map[string]any) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	return out
}

// applyPatch applies a JMAP patch (property paths separated by /, null to remove) to a JSON object.
func applyPatch(obj map[string]any, patch map[string]any) error {
	for path, v := range patch {
		keys := strings.Split(path, "/")
		m := obj
		for _, k := range keys[:len(keys)-1] {
			next, ok := m[k].(map[string]any)
			if !ok {
				if v == nil {
					m = nil // nothing to remove below a missing path
					break
				}
				next = map[string]any{}
				m[k] = next
			}
			m = next
		}
		if m == nil {
			continue
		}
		last := keys[len(keys)-1]
		if v == nil {
			delete(m, last)
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var plain any
		_ = json.Unmarshal(b, &plain)
		m[last] = plain
	}
	return nil
}
