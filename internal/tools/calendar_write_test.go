package tools

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func eventJSON(t *testing.T, in createEventInput, calTZ string) (map[string]any, string) {
	t.Helper()
	ev, err := buildEvent(in, calTZ)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	b, _ := json.Marshal(ev.js)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m, strings.Join(ev.lines, "\n")
}

func TestBuildEvent(t *testing.T) {
	ten := 10
	m, lines := eventJSON(t, createEventInput{Title: "Tandarts", Start: "2026-12-15T10:00", End: "2026-12-15T10:45",
		Location: "Centrum", ReminderMinutes: &ten}, "Europe/Amsterdam")
	if m["start"] != "2026-12-15T10:00:00" || m["timeZone"] != "Europe/Amsterdam" || m["duration"] != "PT45M" ||
		!strings.Contains(lines, "10:00 to 10:45") || !strings.Contains(string(mustJSON(m["alerts"])), `"offset":"-PT10M"`) {
		t.Fatalf("timed event %v\n%s", m, lines)
	}
	// An offset is converted to the event's zone; the DST change on 29 March makes 01:30-03:30 local one hour.
	m, _ = eventJSON(t, createEventInput{Title: "x", Start: "2026-03-29T00:30:00Z", End: "2026-03-29T03:30", TimeZone: "Europe/Amsterdam"}, "")
	if m["start"] != "2026-03-29T01:30:00" || m["duration"] != "PT1H" {
		t.Fatalf("DST event %v", m)
	}
	m, _ = eventJSON(t, createEventInput{Title: "x", Start: "2026-12-14T09:00:00+01:00"}, "")
	if m["timeZone"] != "Etc/UTC" || m["start"] != "2026-12-14T08:00:00" || m["duration"] != "PT1H" {
		t.Fatalf("offset without zone %v", m)
	}
	m, lines = eventJSON(t, createEventInput{Title: "Vakantie", Start: "2026-12-24", End: "2026-12-27", AllDay: true}, "Europe/Amsterdam")
	if m["showWithoutTime"] != true || m["duration"] != "P4D" || m["timeZone"] != nil || !strings.Contains(lines, "all day") {
		t.Fatalf("all-day %v", m)
	}
	m, lines = eventJSON(t, createEventInput{Title: "Sport", Start: "2026-12-02T19:00", Duration: "PT1H30M", Repeat: "weekly",
		RepeatInterval: 2, RepeatUntil: "2027-03-31"}, "Europe/Amsterdam")
	rule, _ := m["recurrenceRule"].(map[string]any)
	if rule["frequency"] != "weekly" || rule["interval"] != float64(2) || rule["until"] != "2027-03-31T23:59:59" || m["recurrenceRules"] != nil ||
		!strings.Contains(lines, "every 2 weeks, until") {
		t.Fatalf("repeat %v\n%s", m, lines)
	}

	for _, bad := range []createEventInput{
		{Title: "x", Start: "2026-12-15T10:00"},                                           // no zone at all
		{Title: "x", Start: "2026-12-15T10:00", TimeZone: "Mars/Olympus"},                 // unknown zone
		{Title: "x", Start: "2026-12-15T10:00", End: "2026-12-15T09:00", TimeZone: "UTC"}, // end before start
		{Title: "x", Start: "2026-12-15T10:00", End: "2026-12-15T11:00", Duration: "PT1H", TimeZone: "UTC"},
		{Title: "x", Start: "2026-12-15T10:00", Duration: "1 hour", TimeZone: "UTC"},
		{Title: "x", Start: "2026-12-15T10:00", Duration: "PT", TimeZone: "UTC"},
		{Title: "x", Start: "2026-12-15", AllDay: true, End: "2026-12-14"},
		{Title: "x", Start: "2026-12-15T10:00", AllDay: true},
		{Title: "x", Start: "2026-12-15T10:00", TimeZone: "UTC", Repeat: "hourly"},
		{Title: "x", Start: "2026-12-15T10:00", TimeZone: "UTC", Repeat: "daily", RepeatCount: 3, RepeatUntil: "2027-01-01"},
		{Title: "x", Start: "2026-12-15T10:00", TimeZone: "UTC", RepeatCount: 3},
	} {
		if _, err := buildEvent(bad, ""); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{45 * time.Minute: "PT45M", 90 * time.Minute: "PT1H30M", 26 * time.Hour: "P1DT2H", 48 * time.Hour: "P2D", 0: "PT0S"} {
		if got := formatDuration(d); got != want {
			t.Errorf("%v = %s, want %s", d, got, want)
		}
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
