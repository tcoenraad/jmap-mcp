package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
	"github.com/kOlapsis/jmap-mcp/internal/testenv"
)

func TestCardPatchAndView(t *testing.T) {
	str := func(s string) *string { return &s }
	emails := []labeledValue{{Value: "Erin <erin@example.org>", Label: "work"}, {Value: "erin@home.example"}}
	phones := []labeledValue{{Value: "+31 6 12345678", Label: "mobile"}, {Value: "053 1234567", Label: "home"}}
	p, lines, err := cardPatch(&contactFields{GivenName: str("Erin"), Surname: str("de Vries"), Emails: &emails, Phones: &phones,
		Organization: str("Voorbeeld BV"), Address: str("Hoofdstraat 1, 1234 AB Enschede"), Birthday: str("--03-14"), Notes: str("")})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 || p["notes"] != nil {
		t.Fatalf("patch %v", p)
	}
	if _, ok := p["notes"]; !ok {
		t.Fatal("empty notes must remove them")
	}
	b, _ := json.Marshal(p)
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(b, &raw)
	raw["id"] = json.RawMessage(`"c1"`)
	d := detailCard(parseCard(raw), nil)
	if d.Name != "Erin de Vries" || d.GivenName != "Erin" || d.Surname != "de Vries" || len(d.Emails) != 2 || d.Emails[0] != (labeledValue{"erin@example.org", "work"}) ||
		d.Phones[0].Label != "mobile" || d.Phones[1].Label != "home" || d.Organization != "Voorbeeld BV" ||
		d.Addresses[0] != "Hoofdstraat 1, 1234 AB Enschede" || d.Birthday != "--03-14" {
		t.Fatalf("details %+v", d)
	}
	for _, bad := range []contactFields{{Emails: &[]labeledValue{{Value: "not an address"}}}, {Birthday: str("14-03")},
		{Phones: &[]labeledValue{{Value: "1", Label: "pager"}}}, {Emails: &[]labeledValue{{Value: "a@b.c", Label: "mobile"}}}} {
		if _, _, err := cardPatch(&bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	// Address components as Stalwart stores them from vCards.
	_ = json.Unmarshal([]byte(`{"id":"c2","name":{"components":[{"kind":"given","value":"Bob"}]},"addresses":{"a":{"countryCode":"NL","components":[
		{"kind":"name","value":"Kerkstraat"},{"kind":"number","value":"5"},{"kind":"postcode","value":"7511 AA"},{"kind":"locality","value":"Enschede"}]}},
		"anniversaries":{"b":{"kind":"birth","date":{"@type":"PartialDate","year":1990,"month":1,"day":2}}}}`), &raw)
	d = detailCard(parseCard(raw), nil)
	if d.Name != "Bob" || d.Addresses[0] != "Kerkstraat 5, 7511 AA Enschede, NL" || d.Birthday != "1990-01-02" {
		t.Fatalf("components %+v", d)
	}
}

func TestOrganizationCardName(t *testing.T) {
	var raw map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"id":"o","kind":"org","organizations":{"o":{"name":"Gemeente Enschede"}}}`), &raw)
	if n := parseCard(raw).fullName(); n != "Gemeente Enschede" {
		t.Fatalf("name %q", n)
	}
}

func TestContactToolSchemasListTheFields(t *testing.T) {
	url := testenv.Replay(t, "testdata/read")
	acct := &Account{Email: "alice@example.test", Client: &jmapc.Client{HTTP: http.DefaultClient, SessionURL: url}}
	cs := connect(t, New(Options{Backend: &staticBackend{accounts: []*Account{acct}}}), nil)
	l, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range l.Tools {
		if tool.Name == "create_contact" || tool.Name == "update_contact" {
			b, _ := json.Marshal(tool.InputSchema)
			for _, f := range []string{"given_name", "emails", "phones", "birthday"} {
				if !strings.Contains(string(b), `"`+f+`"`) {
					t.Errorf("%s schema lacks %s: %s", tool.Name, f, b)
				}
			}
		}
	}
}
