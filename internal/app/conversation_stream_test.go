package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/conversation"
	"github.com/0cv/herdr-mobile-relay/internal/coordinator"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
	"github.com/coder/websocket"
)

// Run the production dispatcher over a real loopback WebSocket. The feed is
// controlled so the test does not depend on a provider's polling interval.
func TestConversationStreamDeliversConsecutiveBatchesWithoutRequests(t *testing.T) {
	s := testServerWithCacheDir(t.TempDir())
	defer s.herdrC.Close()
	session := "123e4567-e89b-12d3-a456-426614174010"
	s.state.CommitInventory([]*coordinator.AgentState{{PaneID: "fixture-pane", Agent: "pi", Cwd: "/fixture", SessionID: session, AgentSessionID: session, TerminalID: "fixture-terminal", ServerSessionID: "primary", Status: "working"}}, s.state.RevisionCounter())
	agent, _ := s.state.Agent("fixture-pane")
	target := protocol.TargetRef{PaneID: agent.PaneID, TerminalID: agent.TerminalID, Generation: agent.Generation, ServerSessionID: agent.ServerSessionID, AgentSessionID: session}
	useProductionHandler(t, s)
	conn, client := connectedClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	feedCtx, stop := context.WithCancel(ctx)
	defer stop()
	feed := &conversationFeed{ctx: feedCtx, cancel: stop, target: target, agent: agent, clients: map[string]time.Time{client.ID(): time.Now()}, subscriptions: map[string]string{client.ID(): "sub"}, waiting: make(map[string]chan struct{}), ready: make(chan struct{}), notify: make(chan struct{})}
	s.conversationLiveMu.Lock()
	s.conversationClients = map[string]*conversationFeed{client.ID(): feed}
	s.conversationLiveMu.Unlock()
	publish := func(seq uint64, text string) {
		feed.publish(conversationBatch{Kind: "batch", Sequence: seq, SourceRevision: "rev", Entries: []conversation.Entry{{ID: "live:one", Role: "assistant", Text: text}}, State: "generating", Capabilities: &conversation.SourceCapabilities{Source: "pi_events"}})
	}
	base := strings.Repeat("first full message ", 32)
	publish(1, base)
	send := func(msg map[string]any) {
		t.Helper()
		msg["pane_id"], msg["target"] = agent.PaneID, target
		data, _ := json.Marshal(msg)
		if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
			t.Fatal(err)
		}
	}
	read := func(request string) (string, conversationBatch) {
		t.Helper()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var envelope struct {
				RequestID string            `json:"request_id"`
				OK        bool              `json:"ok"`
				Phase     string            `json:"phase"`
				Data      conversationBatch `json:"data"`
			}
			if err := json.Unmarshal(raw, &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.RequestID != request {
				continue
			}
			if !envelope.OK {
				t.Fatalf("request failed: %s", raw)
			}
			return envelope.Phase, envelope.Data
		}
	}
	send(map[string]any{"type": "get_conversation_updates", "request_id": "stream", "subscription_id": "sub", "source_revision": "rev", "after": 0, "stream": true, "tool_summaries": true})
	phase, first := read("stream")
	if phase != "streaming" || first.Sequence != 1 || len(first.Entries) != 1 || len(first.TextPatches) != 0 {
		t.Fatalf("first: %s %+v", phase, first)
	}
	publish(2, base+" continuation")
	publish(3, "final version")
	for seq := uint64(2); seq <= 3; seq++ {
		phase, b := read("stream")
		if phase != "streaming" || b.Sequence != seq {
			t.Fatalf("stream order: %s %+v", phase, b)
		}
		if seq == 2 && (len(b.TextPatches) != 1 || b.TextPatches[0].Append != " continuation") {
			t.Fatalf("stream lost suffix optimization: %+v", b)
		}
		if seq == 3 && (len(b.TextPatches) != 0 || len(b.Entries) != 1 || b.Entries[0].Text != "final version") {
			t.Fatalf("rewritten message did not use a full entry: %+v", b)
		}
	}
	fullTool := conversation.ToolActivity{ID: "tool", Name: "read", Output: strings.Repeat("source code\n", 200)}
	feed.publish(conversationBatch{Kind: "batch", Sequence: 4, SourceRevision: "rev", Entries: []conversation.Entry{{ID: "live:tool", Role: "assistant", Tools: []conversation.ToolActivity{fullTool}}}, State: "generating", Capabilities: &conversation.SourceCapabilities{Source: "pi_events"}})
	_, fourth := read("stream")
	tool := fourth.Entries[0].Tools[0]
	if tool.DetailRef == "" || tool.Output != "" {
		t.Fatalf("tool not summarized: %+v", tool)
	}
	if raw, ok := s.conversationToolDetails.Get(conversationScope(agent), tool.DetailRef); !ok || !strings.Contains(string(raw), "source code") {
		t.Fatal("tool detail not retained")
	}
	send(map[string]any{"type": "unwatch_conversation", "request_id": "stop", "subscription_id": "sub"})
	if phase, _ := read("stop"); phase != "completed" {
		t.Fatal("unwatch did not complete")
	}
	if feedCtx.Err() == nil {
		t.Fatal("stream feed was not cancelled")
	}
}
