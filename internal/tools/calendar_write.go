package tools

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // event times are computed in the user's IANA zone, also where the OS has no zoneinfo

	"github.com/mikluko/jmap"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
)

func (s *Server) registerCreateEvent() {
	mcp.AddTool(s.Server, &mcp.Tool{
		Name: "create_event",
		Description: "Create an event in one of the user's calendars, after the user confirms it: title, start, end or duration, time zone, all-day, " +
			"location, description, a reminder and an optional repetition. It invites nobody: no participants are added and no email is sent.",
		Annotations: &mcp.ToolAnnotations{Title: "Create calendar event", DestructiveHint: ptr(false), OpenWorldHint: ptr(true)},
	}, handler(s.createEvent))
}

type createEventInput struct {
	Account         string `json:"account,omitempty" jsonschema:"email address of the connected account to use; defaults to the default account"`
	Title           string `json:"title" jsonschema:"title of the event"`
	Start           string `json:"start" jsonschema:"local start YYYY-MM-DDTHH:MM in time_zone, or RFC 3339 with an offset; YYYY-MM-DD for an all-day event"`
	End             string `json:"end,omitempty" jsonschema:"local end in the same form as start; for an all-day event the last day, included"`
	Duration        string `json:"duration,omitempty" jsonschema:"ISO 8601 duration instead of end, e.g. PT30M, PT1H30M, P2D; default PT1H, or P1D for all-day"`
	AllDay          bool   `json:"all_day,omitempty" jsonschema:"an all-day event, shown without a time"`
	TimeZone        string `json:"time_zone,omitempty" jsonschema:"IANA time zone of start and end, e.g. Europe/Amsterdam; defaults to the calendar's time zone"`
	Calendar        string `json:"calendar,omitempty" jsonschema:"calendar id or name; defaults to the default calendar"`
	Location        string `json:"location,omitempty" jsonschema:"place of the event"`
	Description     string `json:"description,omitempty" jsonschema:"plain-text notes"`
	ReminderMinutes *int   `json:"reminder_minutes,omitempty" jsonschema:"remind this many minutes before the start; omit for no reminder"`
	Repeat          string `json:"repeat,omitempty" jsonschema:"daily, weekly, monthly or yearly; omit for a single event"`
	RepeatInterval  int    `json:"repeat_interval,omitempty" jsonschema:"with repeat: every n days, weeks, months or years; default 1"`
	RepeatCount     int    `json:"repeat_count,omitempty" jsonschema:"with repeat: number of occurrences"`
	RepeatUntil     string `json:"repeat_until,omitempty" jsonschema:"with repeat: last day (YYYY-MM-DD), included; not with repeat_count"`
	Confirm         bool   `json:"confirm,omitempty" jsonschema:"only when the client cannot ask the user itself: set it after the user explicitly approved the event"`
}

var isoDuration = regexp.MustCompile(`^P(\d+W)?(\d+D)?(T(\d+H)?(\d+M)?(\d+S)?)?$`)

// newEvent is a validated event and the human-readable lines the user confirms.
type newEvent struct {
	js    map[string]any
	lines []string
}

func (s *Server) createEvent(ctx context.Context, req *mcp.CallToolRequest, in createEventInput) (*mcp.CallToolResult, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || in.Start == "" {
		return nil, errors.New("title and start are required")
	}
	d := newDialog(req)
	cc, res, err := s.calendars(ctx, d, in.Account)
	if err != nil || res != nil {
		return res, err
	}
	cals, err := cc.list(ctx)
	if err != nil {
		return nil, err
	}
	cal, err := writableCalendar(cals, in.Calendar)
	if err != nil {
		return nil, err
	}
	ev, err := buildEvent(in, deref(cal.TimeZone))
	if err != nil {
		return nil, err
	}
	ev.js["calendarIds"] = map[jmap.ID]bool{cal.ID: true}
	msg := fmt.Sprintf("Create this event in the calendar %q of %s?\n%s", cal.Name, cc.acct.Email, strings.Join(ev.lines, "\n"))
	if res, err := confirmOrArg(ctx, d, "confirm_event", msg, in.Confirm, "Creating a calendar event"); err != nil || res != nil {
		return res, err
	}

	r := &jmap.Request{}
	sid := r.Invoke(&jmapc.CalendarEventSet{Account: cc.id, Create: map[jmap.ID]map[string]any{"new": ev.js}})
	gid := r.Invoke(&jmapc.CalendarEventGet{
		Account: cc.id, IDsRef: &jmap.ResultReference{ResultOf: sid, Name: "CalendarEvent/set", Path: "/created/new/id"},
		Properties: eventDetailProperties,
	})
	resp, err := cc.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	set, err := jmapc.Result[*jmapc.CalendarEventSetResponse](resp, sid)
	if err != nil {
		return nil, err
	}
	if err := jmapc.SetErrors(set.NotCreated); err != nil {
		return nil, err
	}
	created := set.Created["new"]
	if created == nil {
		return nil, errors.New("the server did not report the created event")
	}
	out := map[string]any{"created": true, "id": created.ID}
	if g, err := jmapc.Result[*jmapc.CalendarEventGetResponse](resp, gid); err == nil && len(g.List) > 0 {
		out["event"] = newEventView(g.List[0], calendarNames(cals)).withDetails(g.List[0], cc.acct.Email)
	}
	return text(out), nil
}

// writableCalendar picks the named calendar, or the default one, and checks the user may add events to it.
func writableCalendar(cals []*jmapc.Calendar, key string) (*jmapc.Calendar, error) {
	if len(cals) == 0 {
		return nil, errors.New("the account has no calendar")
	}
	cal := cals[0] // list sorts the default calendar first
	if key != "" {
		var err error
		if cal, err = findCalendar(cals, key); err != nil {
			return nil, err
		}
	}
	if cal.MyRights != nil && !cal.MyRights.MayWriteAll && !cal.MyRights.MayWriteOwn {
		return nil, fmt.Errorf("the calendar %q is read-only", cal.Name)
	}
	return cal, nil
}

// buildEvent turns the tool input into a JSCalendar event. calTZ is the calendar's time zone, used when
// the input names none.
func buildEvent(in createEventInput, calTZ string) (*newEvent, error) {
	ev := &newEvent{js: map[string]any{"@type": "Event", "title": in.Title}}
	ev.lines = append(ev.lines, "Title: "+in.Title)
	if in.End != "" && in.Duration != "" {
		return nil, errors.New("give either end or duration, not both")
	}
	if in.Duration != "" && (!isoDuration.MatchString(in.Duration) || in.Duration == "P" || strings.HasSuffix(in.Duration, "T")) {
		return nil, fmt.Errorf("invalid duration %q: use ISO 8601 such as PT30M, PT1H30M or P2D", in.Duration)
	}

	if in.AllDay {
		start, err := time.Parse("2006-01-02", in.Start)
		if err != nil {
			return nil, fmt.Errorf("an all-day event needs start as YYYY-MM-DD, got %q", in.Start)
		}
		dur := in.Duration
		last := start
		if in.End != "" {
			if last, err = time.Parse("2006-01-02", in.End); err != nil {
				return nil, fmt.Errorf("an all-day event needs end as YYYY-MM-DD, got %q", in.End)
			}
			if last.Before(start) {
				return nil, errors.New("end is before start")
			}
			dur = fmt.Sprintf("P%dD", int(last.Sub(start).Hours()/24)+1)
		}
		if dur == "" {
			dur = "P1D"
		}
		ev.js["start"] = start.Format("2006-01-02T15:04:05")
		ev.js["showWithoutTime"] = true
		ev.js["duration"] = dur
		if in.End != "" && !last.Equal(start) {
			ev.lines = append(ev.lines, fmt.Sprintf("When: all day, %s to %s", start.Format("Mon 2 Jan 2006"), last.Format("Mon 2 Jan 2006")))
		} else {
			ev.lines = append(ev.lines, fmt.Sprintf("When: all day, %s (%s)", start.Format("Mon 2 Jan 2006"), dur))
		}
	} else {
		tz := in.TimeZone
		if tz == "" {
			tz = calTZ
		}
		start, offset, err := parseEventTime(in.Start)
		if err != nil {
			return nil, err
		}
		if tz == "" {
			if !offset {
				return nil, errors.New("time_zone is required: the calendar has no time zone and start has no offset")
			}
			tz = "Etc/UTC"
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("unknown time zone %q: use an IANA name such as Europe/Amsterdam", tz)
		}
		start = inZone(start, offset, loc)
		dur := in.Duration
		var end time.Time
		if in.End != "" {
			e, eOffset, err := parseEventTime(in.End)
			if err != nil {
				return nil, err
			}
			end = inZone(e, eOffset, loc)
			if !end.After(start) {
				return nil, errors.New("end must be after start")
			}
			dur = formatDuration(end.Sub(start))
		}
		if dur == "" {
			dur = "PT1H"
		}
		ev.js["start"] = start.Format("2006-01-02T15:04:05")
		ev.js["timeZone"] = tz
		ev.js["duration"] = dur
		when := fmt.Sprintf("When: %s, %s (%s)", start.Format("Mon 2 Jan 2006 15:04"), tz, dur)
		if !end.IsZero() {
			when = fmt.Sprintf("When: %s to %s, %s", start.Format("Mon 2 Jan 2006 15:04"), end.Format("15:04"), tz)
			if end.YearDay() != start.YearDay() || end.Year() != start.Year() {
				when = fmt.Sprintf("When: %s to %s, %s", start.Format("Mon 2 Jan 2006 15:04"), end.Format("Mon 2 Jan 2006 15:04"), tz)
			}
		}
		ev.lines = append(ev.lines, when)
	}

	if l := strings.TrimSpace(in.Location); l != "" {
		ev.js["locations"] = map[string]any{"1": map[string]any{"@type": "Location", "name": l}}
		ev.lines = append(ev.lines, "Location: "+l)
	}
	if desc := strings.TrimSpace(in.Description); desc != "" {
		ev.js["description"] = desc
		ev.lines = append(ev.lines, "Description: "+desc)
	}
	if m := in.ReminderMinutes; m != nil {
		if *m < 0 || *m > 4*7*24*60 {
			return nil, errors.New("reminder_minutes must be between 0 and 40320 (four weeks)")
		}
		ev.js["alerts"] = map[string]any{"1": map[string]any{
			"@type": "Alert", "action": "display",
			"trigger": map[string]any{"@type": "OffsetTrigger", "offset": "-" + formatDuration(time.Duration(*m)*time.Minute)},
		}}
		ev.lines = append(ev.lines, fmt.Sprintf("Reminder: %d minutes before", *m))
	}
	if err := addRepeat(ev, in); err != nil {
		return nil, err
	}
	return ev, nil
}

func parseEventTime(s string) (t time.Time, offset bool, err error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, false, nil
		}
	}
	return time.Time{}, false, fmt.Errorf("invalid time %q: use YYYY-MM-DDTHH:MM, or YYYY-MM-DD with all_day", s)
}

// inZone reads a wall-clock time in loc, or converts a time with an offset to loc.
func inZone(t time.Time, offset bool, loc *time.Location) time.Time {
	if offset {
		return t.In(loc)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc)
}

// formatDuration writes an exact ISO 8601 duration (PT1H30M, P1DT2H).
func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "PT0S"
	}
	mins := int(d.Round(time.Minute) / time.Minute)
	days, hours, m := mins/(24*60), mins/60%24, mins%60
	out := "P"
	if days > 0 {
		out += fmt.Sprintf("%dD", days)
	}
	if hours > 0 || m > 0 {
		out += "T"
		if hours > 0 {
			out += fmt.Sprintf("%dH", hours)
		}
		if m > 0 {
			out += fmt.Sprintf("%dM", m)
		}
	}
	if out == "P" {
		out = "PT0S"
	}
	return out
}

// addRepeat sets the recurrence. Stalwart reads the singular recurrenceRule of JSCalendar-bis and ignores
// a recurrenceRules array sent over JMAP.
func addRepeat(ev *newEvent, in createEventInput) error {
	if in.Repeat == "" {
		if in.RepeatInterval != 0 || in.RepeatCount != 0 || in.RepeatUntil != "" {
			return errors.New("repeat_interval, repeat_count and repeat_until need repeat")
		}
		return nil
	}
	freq := strings.ToLower(in.Repeat)
	switch freq {
	case "daily", "weekly", "monthly", "yearly":
	default:
		return fmt.Errorf("invalid repeat %q: use daily, weekly, monthly or yearly", in.Repeat)
	}
	if in.RepeatCount != 0 && in.RepeatUntil != "" {
		return errors.New("give either repeat_count or repeat_until, not both")
	}
	if in.RepeatInterval < 0 || in.RepeatCount < 0 || in.RepeatCount > 1000 {
		return errors.New("repeat_interval must be positive and repeat_count between 1 and 1000")
	}
	rule := map[string]any{"@type": "RecurrenceRule", "frequency": freq}
	line := "Repeats: " + freq
	if in.RepeatInterval > 1 {
		rule["interval"] = in.RepeatInterval
		line = fmt.Sprintf("Repeats: every %d %s", in.RepeatInterval, map[string]string{"daily": "days", "weekly": "weeks", "monthly": "months", "yearly": "years"}[freq])
	}
	switch {
	case in.RepeatCount > 0:
		rule["count"] = in.RepeatCount
		line += fmt.Sprintf(", %d times", in.RepeatCount)
	case in.RepeatUntil != "":
		until, err := time.Parse("2006-01-02", in.RepeatUntil)
		if err != nil {
			return fmt.Errorf("repeat_until must be YYYY-MM-DD, got %q", in.RepeatUntil)
		}
		rule["until"] = until.Format("2006-01-02") + "T23:59:59"
		line += ", until " + until.Format("Mon 2 Jan 2006")
	default:
		line += ", without end"
	}
	ev.js["recurrenceRule"] = rule
	ev.lines = append(ev.lines, line)
	return nil
}
