package tools

import (
	"strings"
	"testing"

	"sarak.sh/mikluko/jmap"
	"sarak.sh/mikluko/jmap/mail/mailbox"
)

func TestFolderPatch(t *testing.T) {
	list := []*mailbox.Mailbox{
		{ID: "a", Name: "Inbox", Role: mailbox.RoleInbox},
		{ID: "h", Name: "Archive"},
		{ID: "p", Name: "Projects"},
		{ID: "q", Name: "2026", ParentID: "p"},
		{ID: "t", Name: "Deleted Items", Role: mailbox.RoleTrash},
	}
	str := func(s string) *string { return &s }
	for _, tc := range []struct {
		name   string
		target string
		in     updateFolderInput
		patch  jmap.Patch
		err    string
	}{
		{"role", "h", updateFolderInput{Role: "Archive"}, jmap.Patch{"role": "archive"}, ""},
		{"same role is no change", "t", updateFolderInput{Role: "trash"}, jmap.Patch{}, ""},
		{"clear role", "t", updateFolderInput{Role: "none"}, jmap.Patch{"role": nil}, ""},
		{"role taken", "h", updateFolderInput{Role: "trash"}, nil, `"Deleted Items" already has the role trash`},
		{"unknown role", "h", updateFolderInput{Role: "noselect"}, nil, "unknown role"},
		{"rename", "p", updateFolderInput{Name: " Work "}, jmap.Patch{"name": "Work"}, ""},
		{"move", "h", updateFolderInput{Parent: str("Projects")}, jmap.Patch{"parentId": jmap.ID("p")}, ""},
		{"to top level", "q", updateFolderInput{Parent: str("")}, jmap.Patch{"parentId": nil}, ""},
		{"into itself", "p", updateFolderInput{Parent: str("Projects/2026")}, nil, "into itself"},
		{"unknown parent", "h", updateFolderInput{Parent: str("Nowhere")}, nil, "unknown mailbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var target *mailbox.Mailbox
			for _, mb := range list {
				if string(mb.ID) == tc.target {
					target = mb
				}
			}
			patch, lines, err := folderPatch(list, target, tc.in)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || len(patch) != len(tc.patch) || len(lines) != len(tc.patch) {
				t.Fatalf("patch %v lines %v err %v, want %v", patch, lines, err, tc.patch)
			}
			for k, v := range tc.patch {
				if got, ok := patch[k]; !ok || got != v {
					t.Fatalf("patch[%s] = %v, want %v", k, got, v)
				}
			}
		})
	}
}

func TestHTMLAppend(t *testing.T) {
	if got := htmlAppend("", "quote"); got != "" {
		t.Fatalf("plain-text message got HTML: %q", got)
	}
	got := htmlAppend("<p>Hi</p>", "> a <b> & c\n\n")
	want := `<p>Hi</p><br><br><div style="white-space:pre-wrap">&gt; a &lt;b&gt; &amp; c</div>`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestShareRights(t *testing.T) {
	for access, rights := range shareRights {
		if !rights["mayReadItems"] || rights["mayShare"] || rights["mayDelete"] || rights["mayRename"] {
			t.Errorf("%s: unexpected rights %v", access, rights)
		}
	}
	if shareRights["read"]["mayRemoveItems"] || !shareRights["edit"]["mayRemoveItems"] {
		t.Error("only edit may remove emails")
	}
}
