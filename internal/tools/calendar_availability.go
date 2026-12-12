package tools

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sarak.sh/mikluko/jmap"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
)

func (s *Server) registerAvailability() {
	mcp.AddTool(s.Server, &mcp.Tool{
		Name: "find_free_time",
		Description: "Find times when the user and other people on the same mail server are all free, like a scheduling assistant: " +
			"busy periods per person and the free slots of the requested length within working hours. Only busy or free is visible, never event details. " +
			"People on other servers cannot be checked.",
		Annotations: readOnly("Find free time"),
	}, handler(s.findFreeTime))
}

type freeTimeInput struct {
	Account      string   `json:"account,omitempty" jsonschema:"email address of the connected account to use; defaults to the default account"`
	People       []string `json:"people,omitempty" jsonschema:"email addresses of the other people; the user is always included"`
	After        string   `json:"after,omitempty" jsonschema:"start of the search (YYYY-MM-DD or local YYYY-MM-DDTHH:MM); default now"`
	Before       string   `json:"before,omitempty" jsonschema:"end of the search (same forms); default 7 days after 'after'"`
	TimeZone     string   `json:"time_zone" jsonschema:"IANA time zone for the dates, working hours and results, e.g. Europe/Amsterdam"`
	Duration     string   `json:"duration,omitempty" jsonschema:"length of the meeting, ISO 8601 such as PT30M or PT1H; default PT1H"`
	WorkingHours string   `json:"working_hours,omitempty" jsonschema:"daily window HH:MM-HH:MM; default 09:00-17:00"`
	Weekends     bool     `json:"weekends,omitempty" jsonschema:"also search Saturdays and Sundays"`
	Limit        int      `json:"limit,omitempty" jsonschema:"maximum number of free slots, default 10"`
}

type personAvailability struct {
	Email  string     `json:"email"`
	Status string     `json:"status"`
	Busy   []busyView `json:"busy,omitempty"`
	busy   []busyRange
}

type busyView struct {
	Start  string `json:"start"`
	End    string `json:"end"`
	Status string `json:"status,omitempty"`
}

type busyRange struct {
	start, end time.Time
	status     string
}

type slotView struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

const maxAvailabilityWindow = 31 * 24 * time.Hour

func (s *Server) findFreeTime(ctx context.Context, req *mcp.CallToolRequest, in freeTimeInput) (*mcp.CallToolResult, error) {
	if in.TimeZone == "" {
		return nil, errors.New("time_zone is required, e.g. Europe/Amsterdam")
	}
	loc, err := time.LoadLocation(in.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q", in.TimeZone)
	}
	dur := time.Hour
	if in.Duration != "" {
		m, ok := durationMinutesBefore("-" + strings.TrimPrefix(in.Duration, "-"))
		if !ok || m <= 0 {
			return nil, fmt.Errorf("invalid duration %q: use ISO 8601 such as PT30M or PT1H", in.Duration)
		}
		dur = time.Duration(m) * time.Minute
	}
	dayStart, dayEnd, err := parseWorkingHours(in.WorkingHours)
	if err != nil {
		return nil, err
	}
	from, to, err := freeTimeWindow(in.After, in.Before, loc, s.opts.Now())
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}

	cc, res, err := s.calendars(ctx, newDialog(req), in.Account)
	if err != nil || res != nil {
		return res, err
	}
	if !cc.c.HasCapability(ctx, jmapc.CapAvailability) {
		return nil, errors.New("this mail server does not publish availability")
	}
	ids, err := cc.identities(ctx)
	if err != nil {
		return nil, err
	}
	people := []*personAvailability{{Email: address(ids.me.CalendarAddress)}}
	principals := []jmap.ID{cc.id}
	others, err := parseInvitees(in.People)
	if err != nil {
		return nil, err
	}
	for _, a := range others {
		if ids.mine(a) {
			continue
		}
		p := &personAvailability{Email: a}
		people = append(people, p)
		id, status, err := principalFor(ctx, cc.c, cc.id, a)
		if err != nil {
			return nil, err
		}
		p.Status = status
		principals = append(principals, id)
	}

	r := &jmap.Request{}
	calls := make([]string, len(principals))
	for i, id := range principals {
		if id != "" {
			calls[i] = r.Invoke(&jmapc.GetAvailability{Account: cc.id, ID: id,
				UTCStart: from.UTC().Format("2006-01-02T15:04:05Z"), UTCEnd: to.UTC().Format("2006-01-02T15:04:05Z")})
		}
	}
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	var known [][]busyRange
	for i, p := range people {
		if calls[i] == "" {
			continue
		}
		av, err := jmapc.Result[*jmapc.AvailabilityResponse](resp, calls[i])
		if err != nil {
			p.Status = "unavailable: " + err.Error()
			continue
		}
		p.Status = "ok"
		for _, b := range av.List {
			st, err1 := time.Parse(time.RFC3339, b.UTCStart)
			en, err2 := time.Parse(time.RFC3339, b.UTCEnd)
			if err1 != nil || err2 != nil {
				continue
			}
			p.busy = append(p.busy, busyRange{st, en, b.BusyStatus})
			v := busyView{Start: st.In(loc).Format(time.RFC3339), End: en.In(loc).Format(time.RFC3339)}
			if b.BusyStatus != "confirmed" {
				v.Status = b.BusyStatus
			}
			p.Busy = append(p.Busy, v)
		}
		known = append(known, p.busy)
	}

	slots := freeSlots(known, from, to, loc, dayStart, dayEnd, in.Weekends, dur, limit)
	out := map[string]any{
		"account": cc.acct.Email, "time_zone": in.TimeZone, "from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339),
		"duration": formatDuration(dur), "people": people, "free_slots": slots,
	}
	var missing []string
	for _, p := range people {
		if p.Status != "ok" {
			missing = append(missing, p.Email)
		}
	}
	if len(missing) > 0 {
		out["note"] = "the free slots ignore people whose availability is unknown: " + strings.Join(missing, ", ")
	}
	return text(out), nil
}

// principalFor finds the principal of an address on this server: through Principal/query, or the shared
// accounts of the session when the server disables directory queries.
func principalFor(ctx context.Context, c *jmapc.Client, account jmap.ID, addr string) (jmap.ID, string, error) {
	if c.HasCapability(ctx, jmapc.CapPrincipals) {
		r := &jmap.Request{}
		qid := r.Invoke(&jmapc.PrincipalQuery{Account: account, Filter: &jmapc.PrincipalFilter{Email: addr}})
		resp, err := c.Do(ctx, r)
		if err != nil {
			return "", "", err
		}
		q, err := jmapc.Result[*jmapc.PrincipalQueryResponse](resp, qid)
		if err == nil && len(q.IDs) > 0 {
			return q.IDs[0], "", nil
		}
		if err == nil {
			return "", "unknown: not a user of this mail server", nil
		}
		var me *jmapc.MethodError
		if !errors.As(err, &me) || me.Type != "forbidden" {
			return "", "", err
		}
	}
	sess, err := c.Session(ctx)
	if err != nil {
		return "", "", err
	}
	for id, a := range sess.Accounts {
		if strings.EqualFold(a.Name, addr) {
			return id, "", nil
		}
	}
	return "", "unknown: the mail server does not allow looking up people (directory queries are off) and this person shares no account with the user", nil
}

func parseWorkingHours(s string) (start, end time.Duration, err error) {
	if s == "" {
		s = "09:00-17:00"
	}
	parts := strings.Split(s, "-")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid working_hours %q: use HH:MM-HH:MM", s)
	}
	parse := func(v string) (time.Duration, error) {
		t, err := time.Parse("15:04", strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("invalid working_hours %q: use HH:MM-HH:MM", s)
		}
		return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
	}
	if start, err = parse(parts[0]); err != nil {
		return 0, 0, err
	}
	if end, err = parse(parts[1]); err != nil {
		return 0, 0, err
	}
	if end <= start {
		return 0, 0, fmt.Errorf("working_hours %q ends before it starts", s)
	}
	return start, end, nil
}

// freeTimeWindow resolves the search range in loc; dates without a time start at midnight.
func freeTimeWindow(afterIn, beforeIn string, loc *time.Location, now time.Time) (time.Time, time.Time, error) {
	parse := func(v string) (time.Time, error) {
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, v, loc); err == nil {
				return t, nil
			}
		}
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t.In(loc), nil
		}
		return time.Time{}, fmt.Errorf("invalid date %q: use YYYY-MM-DD or YYYY-MM-DDTHH:MM", v)
	}
	from := now.In(loc).Truncate(time.Minute)
	var err error
	if afterIn != "" {
		if from, err = parse(afterIn); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	to := from.Add(defaultEventWindow)
	if beforeIn != "" {
		if to, err = parse(beforeIn); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, errors.New("'before' must be later than 'after'")
	}
	if to.Sub(from) > maxAvailabilityWindow {
		return time.Time{}, time.Time{}, errors.New("search at most 31 days at a time")
	}
	return from, to, nil
}

// freeSlots walks the working hours of each day in steps of 15 minutes and returns the first slots of length
// dur in which nobody is busy; each slot is extended to the whole free stretch it starts.
func freeSlots(busy [][]busyRange, from, to time.Time, loc *time.Location, dayStart, dayEnd time.Duration, weekends bool, dur time.Duration, limit int) []slotView {
	var all []busyRange
	for _, b := range busy {
		all = append(all, b...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].start.Before(all[j].start) })
	conflicts := func(st, en time.Time) (time.Time, bool) {
		var until time.Time
		hit := false
		for _, b := range all {
			if b.start.Before(en) && b.end.After(st) {
				hit = true
				if b.end.After(until) {
					until = b.end
				}
			}
		}
		return until, hit
	}
	var out []slotView
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	for ; day.Before(to) && len(out) < limit; day = day.AddDate(0, 0, 1) {
		if !weekends && (day.Weekday() == time.Saturday || day.Weekday() == time.Sunday) {
			continue
		}
		open := day.Add(dayStart)
		closeAt := day.Add(dayEnd)
		if open.Before(from) {
			open = from
			if m := open.Minute() % 15; m != 0 || open.Second() != 0 {
				open = open.Truncate(time.Minute).Add(time.Duration(15-m) * time.Minute)
			}
		}
		if closeAt.After(to) {
			closeAt = to
		}
		for st := open; !st.Add(dur).After(closeAt) && len(out) < limit; {
			if until, hit := conflicts(st, st.Add(dur)); hit {
				st = until
				if m := st.In(loc).Minute() % 15; m != 0 {
					st = st.Truncate(time.Minute).Add(time.Duration(15-m) * time.Minute)
				}
				continue
			}
			end := st.Add(dur)
			for !end.Add(15 * time.Minute).After(closeAt) {
				if _, hit := conflicts(end, end.Add(15*time.Minute)); hit {
					break
				}
				end = end.Add(15 * time.Minute)
			}
			out = append(out, slotView{Start: st.In(loc).Format(time.RFC3339), End: end.In(loc).Format(time.RFC3339)})
			st = end
		}
	}
	return out
}
