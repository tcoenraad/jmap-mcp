package tools

import (
	"context"
	"testing"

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
