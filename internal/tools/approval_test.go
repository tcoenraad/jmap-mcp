package tools

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestClientApprovalSkipsOnlyOutgoingConfirmations(t *testing.T) {
	for _, clientApproval := range []bool{false, true} {
		srv := New(Options{Backend: &staticBackend{}, ClientApproval: clientApproval})
		mcp.AddTool(srv.Server, &mcp.Tool{Name: "outgoing"}, handler(func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, error) {
			if res, err := srv.confirmOutgoing(ctx, newDialog(req), "k", "Send?", false, "Sending"); err != nil || res != nil {
				return res, err
			}
			return message("sent"), nil
		}))
		mcp.AddTool(srv.Server, &mcp.Tool{Name: "other"}, handler(func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, error) {
			if res, err := confirmOrArg(ctx, newDialog(req), "k", "Delete?", false, "Deleting"); err != nil || res != nil {
				return res, err
			}
			return message("deleted"), nil
		}))
		asked := 0
		cs := connect(t, srv, func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked++
			return &mcp.ElicitResult{Action: "decline"}, nil
		})
		txt, isErr := call(t, cs, "outgoing", nil)
		if clientApproval != (!isErr && txt == "sent") || asked != map[bool]int{false: 1, true: 0}[clientApproval] {
			t.Fatalf("client approval %v: outgoing %q (error %v), asked %d", clientApproval, txt, isErr, asked)
		}
		if txt, isErr := call(t, cs, "other", nil); !isErr || txt == "deleted" {
			t.Fatalf("client approval %v: other confirmations must still be asked: %q", clientApproval, txt)
		}
	}
}

func TestSendLater(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 30, 0, 0, time.UTC)
	got, err := sendLater("2026-12-12T08:00", "Europe/Amsterdam", now)
	if err != nil || got.UTC().Format(time.RFC3339) != "2026-12-12T07:00:00Z" {
		t.Fatalf("%v %v", got, err)
	}
	if z, err := sendLater("", "", now); err != nil || !z.IsZero() {
		t.Fatal("empty send_at must mean now")
	}
	for _, bad := range [][2]string{{"2026-12-12T08:00", ""}, {"2026-12-11T08:00:00Z", ""}, {"2027-02-01T08:00:00Z", ""}, {"tomorrow", "UTC"}} {
		if _, err := sendLater(bad[0], bad[1], now); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	for _, c := range []string{"Werk", "klant-a", "x_1"} {
		if _, err := categoryKeyword(c); err != nil {
			t.Errorf("%s: %v", c, err)
		}
	}
	for _, c := range []string{"Rode categorie", "$seen", "privé", ""} {
		if _, err := categoryKeyword(c); err == nil {
			t.Errorf("accepted category %q", c)
		}
	}
}
