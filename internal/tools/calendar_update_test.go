package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
)

func stateOf(t *testing.T, js string) *eventState {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		t.Fatal(err)
	}
	return parseEventState(raw)
}

var aliceIDs = newIdentities([]*jmapc.ParticipantIdentity{
	{CalendarAddress: "mailto:alice@example.test", IsDefault: true, Name: "Alice"},
	{CalendarAddress: "mailto:alice.alias@example.test"},
}, "alice@example.test")

const invitation = `{"id":"g","title":"Overleg","start":"2026-12-16T14:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H",
	"organizerCalendarAddress":"mailto:carol@example.org",
	"participants":{"a":{"calendarAddress":"mailto:Alice.Alias@example.test","participationStatus":"needs-action"},
		"c":{"calendarAddress":"mailto:carol@example.org","roles":{"owner":true}},"d":{"calendarAddress":"mailto:dave@example.org"}}}`

func TestReplyPatch(t *testing.T) {
	st := stateOf(t, invitation)
	patch, lines, notify, err := replyPatch(st, aliceIDs, "maybe", "Kan het om 15:00?")
	if err != nil || patch["participants/a/participationStatus"] != "tentative" || patch["participants/a/participationComment"] != "Kan het om 15:00?" || len(notify) != 1 || !strings.HasPrefix(notify[0], "carol@example.org") ||
		!strings.Contains(lines[0], "was needs-action") {
		t.Fatalf("reply %v %v %v %v", patch, lines, notify, err)
	}
	if _, _, _, err := replyPatch(st, aliceIDs, "perhaps", ""); err == nil {
		t.Error("invalid reply accepted")
	}
	own := stateOf(t, `{"id":"x","title":"Own","start":"2026-12-16T14:00:00","duration":"PT1H"}`)
	if _, _, _, err := replyPatch(own, aliceIDs, "accepted", ""); err == nil {
		t.Error("reply to own event accepted")
	}
}

func TestChangePatch(t *testing.T) {
	title := "Nieuw"
	if _, _, _, err := changePatch(stateOf(t, invitation), aliceIDs, &updateEventInput{Title: &title}); err == nil || !strings.Contains(err.Error(), "only the organizer") {
		t.Fatalf("attendee change: %v", err)
	}

	own := stateOf(t, `{"id":"x","title":"Tandarts","start":"2026-12-15T10:00:00","timeZone":"Europe/Amsterdam","duration":"PT45M"}`)
	empty, minus := "", -1
	patch, lines, notify, err := changePatch(own, aliceIDs, &updateEventInput{Start: "2026-12-15T11:30", Location: &empty, ReminderMinutes: &minus,
		Invite: []string{"Bob <BOB@example.org>", "bob@example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	if patch["start"] != "2026-12-15T11:30:00" || patch["duration"] != "PT45M" || patch["timeZone"] != "Europe/Amsterdam" ||
		patch["locations"] != nil || patch["alerts"] != nil || patch["organizerCalendarAddress"] != "mailto:alice@example.test" ||
		patch["participants/"+participantKey("bob@example.org")] == nil || len(notify) != 1 || notify[0] != "bob@example.org" {
		t.Fatalf("patch %v notify %v", patch, notify)
	}
	if _, ok := patch["locations"]; !ok {
		t.Fatal("location not removed")
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Tue 15 Dec 2026 11:30, Europe/Amsterdam (PT45M)") {
		t.Fatalf("lines %v", lines)
	}

	// Only the zone changes: the clock time stays.
	patch, _, _, err = changePatch(own, aliceIDs, &updateEventInput{TimeZone: "Europe/London"})
	if err != nil || patch["start"] != "2026-12-15T10:00:00" || patch["timeZone"] != "Europe/London" || patch["duration"] != "PT45M" {
		t.Fatalf("zone change %v %v", patch, err)
	}
	// Timed to all-day.
	allDay := true
	patch, _, _, err = changePatch(own, aliceIDs, &updateEventInput{AllDay: &allDay, Start: "2026-12-15"})
	if err != nil || patch["showWithoutTime"] != true || patch["duration"] != "P1D" || patch["timeZone"] != nil {
		t.Fatalf("all-day %v %v", patch, err)
	}
	if _, _, _, err := changePatch(own, aliceIDs, &updateEventInput{AllDay: &allDay}); err == nil {
		t.Error("all_day without start accepted")
	}

	organized := stateOf(t, `{"id":"m","title":"Lunch","start":"2026-12-21T12:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H",
		"organizerCalendarAddress":"mailto:alice@example.test",
		"participants":{"o":{"calendarAddress":"mailto:alice@example.test","roles":{"owner":true}},"p":{"calendarAddress":"mailto:bob@example.org"}}}`)
	patch, _, notify, err = changePatch(organized, aliceIDs, &updateEventInput{Uninvite: []string{"bob@example.org"}})
	if err != nil || patch["participants/p"] != nil || len(notify) != 1 {
		t.Fatalf("uninvite %v %v %v", patch, notify, err)
	}
	if _, ok := patch["participants/p"]; !ok {
		t.Fatal("participant not removed")
	}
	// Regression: a new invitee must not take the key of an existing participant.
	withBob := stateOf(t, `{"id":"m","title":"Koffie","start":"2026-12-23T10:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H",
		"organizerCalendarAddress":"mailto:alice@example.test","participants":{"`+participantKey("bob@example.org")+`":{"calendarAddress":"mailto:bob@example.org"},
		"`+participantKey("alice@example.test")+`":{"calendarAddress":"mailto:alice@example.test","roles":{"owner":true}}}}`)
	patch, _, notify, err = changePatch(withBob, aliceIDs, &updateEventInput{Invite: []string{"erin@example.org"}})
	if err != nil || len(patch) != 1 || patch["participants/"+participantKey("erin@example.org")] == nil || len(notify) != 2 {
		t.Fatalf("second invite %v %v %v", patch, notify, err)
	}
	if _, _, _, err := changePatch(organized, aliceIDs, &updateEventInput{Invite: []string{"alice.alias@example.test"}}); err == nil {
		t.Error("inviting oneself accepted")
	}
	if _, _, _, err := changePatch(organized, aliceIDs, &updateEventInput{Invite: []string{"bob@example.org"}}); err == nil {
		t.Error("an empty change accepted")
	}

	occ := stateOf(t, `{"id":"h1","baseEventId":"f","title":"Yoga","start":"2026-12-15T20:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H"}`)
	if _, _, _, err := changePatch(occ, aliceIDs, &updateEventInput{Repeat: "none"}); err == nil || !strings.Contains(err.Error(), "event id f") {
		t.Fatalf("occurrence repeat: %v", err)
	}
	if !strings.Contains(occ.describe(), "this occurrence only") {
		t.Fatalf("describe %s", occ.describe())
	}
}

func TestIdentities(t *testing.T) {
	st := stateOf(t, invitation)
	if aliceIDs.organizes(st) || len(aliceIDs.others(st)) != 2 || !aliceIDs.mine("alice.alias@example.test") || aliceIDs.me.CalendarAddress != "mailto:alice@example.test" {
		t.Fatalf("identities %+v others %v", aliceIDs, aliceIDs.others(st))
	}
	if _, err := parseInvitees([]string{"not an address"}); err == nil {
		t.Error("invalid address accepted")
	}
}

func TestApplyPatch(t *testing.T) {
	obj := map[string]any{"title": "a", "locations": map[string]any{"1": map[string]any{"name": "x"}}, "participants": map[string]any{"p": map[string]any{"name": "Bob"}}}
	err := applyPatch(obj, map[string]any{"title": "b", "locations": nil, "participants/q": map[string]bool{"attendee": true}, "participants/p": nil, "alerts/1/action": "display"})
	if err != nil {
		t.Fatal(err)
	}
	parts := obj["participants"].(map[string]any)
	if obj["title"] != "b" || obj["locations"] != nil || parts["p"] != nil || parts["q"].(map[string]any)["attendee"] != true ||
		obj["alerts"].(map[string]any)["1"].(map[string]any)["action"] != "display" {
		t.Fatalf("patched %v", obj)
	}
	// Removing below a missing path must not touch a same-named key higher up.
	obj = map[string]any{"action": "keep"}
	_ = applyPatch(obj, map[string]any{"virtualLocations/1/action": nil})
	if obj["action"] != "keep" {
		t.Fatalf("removed the wrong key: %v", obj)
	}
}

func TestAppearance(t *testing.T) {
	js := map[string]any{}
	var lines []string
	if err := addAppearance(js, &lines, "tentative", []string{"Werk", " Werk ", "Prive"}, true); err != nil {
		t.Fatal(err)
	}
	kw := js["keywords"].(map[string]bool)
	if js["status"] != "tentative" || js["freeBusyStatus"] != "busy" || js["privacy"] != "private" || len(kw) != 2 || !kw["Werk"] || len(lines) != 3 {
		t.Fatalf("%v %v", js, lines)
	}
	if err := addAppearance(map[string]any{}, &lines, "away", nil, false); err == nil {
		t.Error("invalid show_as accepted")
	}
	own := stateOf(t, `{"id":"x","title":"T","start":"2026-12-15T10:00:00","timeZone":"Europe/Amsterdam","duration":"PT1H"}`)
	off, none := false, []string{}
	patch, _, _, err := changePatch(own, aliceIDs, &updateEventInput{ShowAs: "free", Private: &off, Categories: &none})
	if err != nil || patch["freeBusyStatus"] != "free" || patch["privacy"] != "public" || len(patch["keywords"].(map[string]bool)) != 0 {
		t.Fatalf("update appearance %v %v", patch, err)
	}
	patch, _, _, _ = changePatch(own, aliceIDs, &updateEventInput{ShowAs: "busy"})
	if _, ok := patch["keywords"]; ok || patch["freeBusyStatus"] != "busy" {
		t.Fatalf("categories must stay when not given: %v", patch)
	}
}
