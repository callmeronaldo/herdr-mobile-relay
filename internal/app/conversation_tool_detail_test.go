package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/conversation"
	"github.com/0cv/herdr-mobile-relay/internal/coordinator"
	"github.com/coder/websocket"
)

func TestConversationToolDetailExactTarget(t *testing.T) {
	s := testServerWithCacheDir(t.TempDir())
	defer s.herdrC.Close()
	s.state.CommitInventory([]*coordinator.AgentState{
		{PaneID: "pane-1", Agent: "pi", Cwd: "/fixture", SessionID: "session-1", TerminalID: "terminal-1", ServerSessionID: "primary", Status: "working"},
		{PaneID: "pane-2", Agent: "pi", Cwd: "/fixture", SessionID: "session-2", TerminalID: "terminal-2", ServerSessionID: "primary", Status: "working"},
	}, s.state.RevisionCounter())
	agent, _ := s.state.Agent("pane-1")
	other, _ := s.state.Agent("pane-2")
	full := conversation.ToolActivity{ID: "tool", Name: "read", Output: strings.Repeat("fixture output\n", 100)}
	ref := s.conversationToolDetails.Summarize(conversationScope(agent), []conversation.Entry{{ID: "entry", Tools: []conversation.ToolActivity{full}}})[0].Tools[0].DetailRef
	useProductionHandler(t, s)
	conn, _ := connectedClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	request := func(id string, target *coordinator.AgentState, ok bool) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"type": "get_conversation_tool_detail", "request_id": id, "pane_id": target.PaneID, "target": target.TargetRef(), "detail_ref": ref})
		if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var reply struct {
				RequestID string                    `json:"request_id"`
				OK        bool                      `json:"ok"`
				Data      conversation.ToolActivity `json:"data"`
			}
			if err = json.Unmarshal(data, &reply); err != nil {
				t.Fatal(err)
			}
			if reply.RequestID != id {
				continue
			}
			if reply.OK != ok || ok && reply.Data.Output != full.Output || !ok && reply.Data.Output != "" {
				t.Fatalf("unexpected reply: %s", data)
			}
			return
		}
	}
	request("own", agent, true)
	request("other", other, false)
}
