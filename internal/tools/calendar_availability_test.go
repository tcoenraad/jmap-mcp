package tools

import (
	"testing"
	"time"
)

func TestFreeSlots(t *testing.T) {
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	at := func(d, hm string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02 15:04", d+" "+hm, ams)
		return v
	}
	bob := []busyRange{{at("2026-12-15", "10:00"), at("2026-12-15", "11:00"), "confirmed"}, {at("2026-12-15", "14:00"), at("2026-12-15", "14:30"), "tentative"}}
	me := []busyRange{{at("2026-12-15", "09:00"), at("2026-12-15", "09:30"), "confirmed"}}
	slots := freeSlots([][]busyRange{me, bob}, at("2026-12-15", "00:00"), at("2026-12-16", "00:00"), ams, 9*time.Hour, 17*time.Hour, false, time.Hour, 10)
	want := []slotView{
		{"2026-12-15T11:00:00+01:00", "2026-12-15T14:00:00+01:00"},
		{"2026-12-15T14:30:00+01:00", "2026-12-15T17:00:00+01:00"},
	}
	if len(slots) != len(want) {
		t.Fatalf("slots %v", slots)
	}
	for i := range want {
		if slots[i] != want[i] {
			t.Fatalf("slot %d = %v, want %v", i, slots[i], want[i])
		}
	}
	// Weekends are skipped unless asked; a window starting mid-morning rounds up to the quarter.
	sat := freeSlots(nil, at("2026-12-19", "00:00"), at("2026-12-20", "00:00"), ams, 9*time.Hour, 17*time.Hour, false, time.Hour, 10)
	if len(sat) != 0 {
		t.Fatalf("weekend slots %v", sat)
	}
	mid := freeSlots(nil, at("2026-12-15", "10:07"), at("2026-12-15", "12:00"), ams, 9*time.Hour, 17*time.Hour, false, 30*time.Minute, 10)
	if len(mid) != 1 || mid[0].Start != "2026-12-15T10:15:00+01:00" || mid[0].End != "2026-12-15T12:00:00+01:00" {
		t.Fatalf("mid-morning %v", mid)
	}
}

func TestWorkingHoursAndWindow(t *testing.T) {
	if s, e, err := parseWorkingHours("08:30-12:00"); err != nil || s != 8*time.Hour+30*time.Minute || e != 12*time.Hour {
		t.Fatalf("%v %v %v", s, e, err)
	}
	for _, bad := range []string{"9-17", "17:00-09:00", "nine"} {
		if _, _, err := parseWorkingHours(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	ams, _ := time.LoadLocation("Europe/Amsterdam")
	if _, _, err := freeTimeWindow("2026-12-01", "2027-02-01", ams, time.Now()); err == nil {
		t.Error("a window over 31 days accepted")
	}
}
