package tools

import (
	"testing"

	jmail "sarak.sh/mikluko/jmap/mail"
	"sarak.sh/mikluko/jmap/mail/identity"
)

func TestChooseIdentityLikeAMailApp(t *testing.T) {
	ids := []*identity.Identity{
		{ID: "b", Name: "Twan", Email: "twan@coenraad.net"},
		{ID: "c", Name: "Twan", Email: "twan@trustboundary.eu"},
		{ID: "f", Name: "Twan", Email: "jinte@coenraad.net"},
		{ID: "g", Name: "Twan", Email: "jinte@coenraad.net"},
	}
	to := func(emails ...string) []*jmail.Address {
		var out []*jmail.Address
		for _, e := range emails {
			out = append(out, &jmail.Address{Email: e})
		}
		return out
	}
	for _, tc := range []struct {
		name, want, own string
		recipients      []*jmail.Address
		id              string // empty: ask
	}{
		{"explicit wins", "twan@trustboundary.eu", "twan@coenraad.net", to("twan@coenraad.net"), "c"},
		{"reply from the address it was sent to", "", "twan@coenraad.net", to("someone@example.org", "twan@trustboundary.eu"), "c"},
		{"new message from the account's own address", "", "twan@coenraad.net", to("someone@example.org"), "b"},
		{"shared mailbox sends as itself", "", "TWAN@trustboundary.eu", nil, "c"},
		{"reply sent to several own addresses asks", "", "twan@coenraad.net", to("twan@coenraad.net", "twan@trustboundary.eu"), ""},
		{"two identities for the own address ask", "", "jinte@coenraad.net", nil, ""},
		{"no own identity asks", "", "juna@coenraad.net", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, labels, err := chooseIdentity(ids, tc.want, tc.recipients, tc.own)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case tc.id == "" && (id != nil || len(labels) != len(ids)):
				t.Fatalf("want a question, got %+v %v", id, labels)
			case tc.id != "" && (id == nil || string(id.ID) != tc.id):
				t.Fatalf("got %+v, want %s", id, tc.id)
			}
		})
	}
	if _, _, err := chooseIdentity(ids, "nobody@example.org", nil, "twan@coenraad.net"); err == nil {
		t.Fatal("unknown identity accepted")
	}
}
