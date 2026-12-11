package tools

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEventWindow(t *testing.T) {
	now := time.Date(2026, 12, 11, 20, 15, 30, 0, time.FixedZone("CET", 3600))
	for _, c := range []struct{ after, before, wantA, wantB, err string }{
		{"", "", "2026-12-11T19:15:30Z", "2026-12-18T19:15:30Z", ""},
		{"2026-12-14", "", "2026-12-14T00:00:00", "2026-12-21T00:00:00", ""},
		{"2026-12-14", "2026-12-15", "2026-12-14T00:00:00", "2026-12-15T00:00:00", ""},
		{"", "2026-12-21T09:00:00+01:00", "2026-12-14T08:00:00Z", "2026-12-21T08:00:00Z", ""},
		{"2026-12-14T08:30", "2026-12-14T12:00:00Z", "2026-12-14T08:30:00", "2026-12-14T12:00:00Z", ""},
		{"2026-12-15", "2026-12-14", "", "", "later"},
		{"tomorrow", "", "", "", "invalid date"},
	} {
		a, b, err := eventWindow(c.after, c.before, now)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q..%q: error %v, want %q", c.after, c.before, err, c.err)
			}
			continue
		}
		if err != nil || a != c.wantA || b != c.wantB {
			t.Errorf("%q..%q = %q..%q, %v; want %q..%q", c.after, c.before, a, b, err, c.wantA, c.wantB)
		}
	}
}

func TestDurationMinutesBefore(t *testing.T) {
	for in, want := range map[string]int{"-PT15M": 15, "-P1D": 1440, "-PT1H30M": 90, "-P1W": 10080, "PT5M": -5, "-PT0S": 0} {
		if got, ok := durationMinutesBefore(in); !ok || got != want {
			t.Errorf("%s = %d %v, want %d", in, got, ok, want)
		}
	}
	if _, ok := durationMinutesBefore("15 minutes"); ok {
		t.Error("invalid duration accepted")
	}
}

func TestEventView(t *testing.T) {
	var raw map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"id":"h1","baseEventId":"f","recurrenceId":"2026-12-15T20:00:00","calendarIds":{"b":true},
		"title":"Yoga","start":"2026-12-15T20:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H","status":"confirmed",
		"description":"Bring a mat","locations":{"2":{"name":"Gym"},"1":{"name":"Hall A"}},
		"virtualLocations":{"v":{"uri":"https://meet.example.org/x"}},
		"participants":{"o":{"name":"Carol","email":"carol@example.org","roles":{"owner":true},"participationStatus":"accepted"},
			"a":{"name":"Alice","calendarAddress":"mailto:Alice@Example.test","roles":{"attendee":true},"participationStatus":"tentative"}},
		"alerts":{"x":{"trigger":{"@type":"OffsetTrigger","offset":"-PT15M"}},"y":{"trigger":{"@type":"AbsoluteTrigger","when":"2026-12-15T10:00:00Z"}}}}`), &raw)
	v := newEventView(raw, map[string]string{"b": "Personal"})
	if v.BaseEventID != "f" || !v.Recurring || v.Location != "Hall A; Gym" || len(v.Calendars) != 1 || v.Calendars[0] != "Personal" || v.Status != "" {
		t.Fatalf("view %+v", v)
	}
	d := v.withDetails(raw, newIdentities(nil, "alice@example.test"), defaultBodyLen)
	if d.Organizer == nil || d.Organizer.Email != "carol@example.org" || len(d.Participants) != 1 || !d.Participants[0].IsYou ||
		d.YourStatus != "tentative" || len(d.Links) != 1 || len(d.ReminderMinutes) != 1 || d.ReminderMinutes[0] != 15 {
		t.Fatalf("details %+v", d)
	}
}
