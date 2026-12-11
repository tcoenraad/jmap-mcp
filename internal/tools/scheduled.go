package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mikluko/jmap"
	"github.com/mikluko/jmap/mail/email"
	"github.com/mikluko/jmap/mail/emailsubmission"
	"github.com/mikluko/jmap/mail/mailbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kOlapsis/jmap-mcp/internal/jmapc"
	"github.com/kOlapsis/jmap-mcp/internal/mailview"
)

func (s *Server) registerScheduled() {
	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "list_scheduled_emails",
		Description: "List emails scheduled with send_email's send_at that have not left yet: id, send time, subject and recipients.",
		Annotations: readOnly("List scheduled emails"),
	}, handler(s.listScheduled))

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "cancel_scheduled_emails",
		Description: "Cancel scheduled emails before they leave; each goes back to the Drafts mailbox, like an Outbox in a mail app.",
		Annotations: &mcp.ToolAnnotations{Title: "Cancel scheduled emails", IdempotentHint: true, DestructiveHint: ptr(false)},
	}, handler(s.cancelScheduled))
}

type listScheduledInput struct {
	Account string `json:"account,omitempty" jsonschema:"email address of the connected account to use; defaults to the default account"`
}

type scheduledView struct {
	ID      string   `json:"id"`
	EmailID string   `json:"email_id"`
	SendAt  string   `json:"send_at,omitempty"`
	Subject string   `json:"subject,omitempty"`
	To      []string `json:"to,omitempty"`
}

// pending returns the submissions waiting to be sent, with their emails.
func (m *mailContext) pending(ctx context.Context, emailIDs []jmap.ID) ([]scheduledView, error) {
	var filter emailsubmission.Filter = &emailsubmission.FilterCondition{UndoStatus: "pending", EmailIDs: emailIDs}
	r := &jmap.Request{}
	qid := r.Invoke(&emailsubmission.Query{Account: m.id, Filter: filter})
	gid := r.Invoke(&emailsubmission.Get{Account: m.id, ReferenceIDs: &jmap.ResultReference{ResultOf: qid, Name: "EmailSubmission/query", Path: "/ids"},
		Properties: []string{"id", "emailId", "sendAt", "undoStatus"}})
	eid := r.Invoke(&email.Get{Account: m.id, ReferenceIDs: &jmap.ResultReference{ResultOf: gid, Name: "EmailSubmission/get", Path: "/list/*/emailId"},
		Properties: []string{"id", "subject", "to", "cc", "bcc"}})
	resp, err := m.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	g, err := jmapc.Result[*emailsubmission.GetResponse](resp, gid)
	if err != nil {
		return nil, err
	}
	emails := map[jmap.ID]*email.Email{}
	if e, err := jmapc.Result[*email.GetResponse](resp, eid); err == nil {
		for _, x := range e.List {
			emails[x.ID] = x
		}
	}
	out := make([]scheduledView, 0, len(g.List))
	for _, sub := range g.List {
		if sub.UndoStatus != "pending" {
			continue
		}
		v := scheduledView{ID: string(sub.ID), EmailID: string(sub.EmailID)}
		if sub.SendAt != nil {
			v.SendAt = sub.SendAt.UTC().Format(time.RFC3339)
		}
		if e := emails[sub.EmailID]; e != nil {
			v.Subject = e.Subject
			v.To = mailview.Addresses(append(append(e.To, e.CC...), e.BCC...))
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) listScheduled(ctx context.Context, req *mcp.CallToolRequest, in listScheduledInput) (*mcp.CallToolResult, error) {
	m, res, err := s.mail(ctx, newDialog(req), in.Account)
	if err != nil || res != nil {
		return res, err
	}
	list, err := m.pending(ctx, nil)
	if err != nil {
		return nil, err
	}
	return text(map[string]any{"account": m.acct.Email, "scheduled": list}), nil
}

type cancelScheduledInput struct {
	Account string   `json:"account,omitempty" jsonschema:"email address of the connected account to use; defaults to the default account"`
	IDs     []string `json:"ids" jsonschema:"ids from list_scheduled_emails, or the email ids of scheduled messages"`
}

func (s *Server) cancelScheduled(ctx context.Context, req *mcp.CallToolRequest, in cancelScheduledInput) (*mcp.CallToolResult, error) {
	if err := checkIDs(in.IDs); err != nil {
		return nil, err
	}
	m, res, err := s.mail(ctx, newDialog(req), in.Account)
	if err != nil || res != nil {
		return res, err
	}
	all, err := m.pending(ctx, nil)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range in.IDs {
		want[id] = true
	}
	list, err := m.mailboxes(ctx)
	if err != nil {
		return nil, err
	}
	drafts, err := findMailbox(list, string(mailbox.RoleDrafts))
	if err != nil {
		return nil, errors.New("this account has no drafts mailbox")
	}
	sent, _ := findMailbox(list, string(mailbox.RoleSent))
	set := &emailsubmission.Set{Account: m.id, Update: map[jmap.ID]jmap.Patch{}, OnSuccessUpdateEmail: map[jmap.ID]jmap.Patch{}}
	var matched []scheduledView
	for _, v := range all {
		if !want[v.ID] && !want[v.EmailID] {
			continue
		}
		delete(want, v.ID)
		delete(want, v.EmailID)
		matched = append(matched, v)
		set.Update[jmap.ID(v.ID)] = jmap.Patch{"undoStatus": "canceled"}
		back := jmap.Patch{"keywords/$draft": true, "mailboxIds/" + string(drafts.ID): true}
		if sent != nil {
			back["mailboxIds/"+string(sent.ID)] = nil
		}
		set.OnSuccessUpdateEmail[jmap.ID(v.ID)] = back
	}
	for id := range want {
		return nil, fmt.Errorf("%s is not a scheduled email that is still pending (it may have been sent already)", id)
	}
	r := &jmap.Request{}
	sid := r.Invoke(set)
	resp, err := m.c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	out, err := jmapc.Result[*emailsubmission.SetResponse](resp, sid)
	if err != nil {
		return nil, err
	}
	if err := jmapc.SetErrors(out.NotUpdated); err != nil {
		return nil, err
	}
	return text(map[string]any{"canceled": matched, "moved_to": drafts.Name}), nil
}
