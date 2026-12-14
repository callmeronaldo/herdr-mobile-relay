package app

import (
	"testing"

	"github.com/0cv/herdr-mobile-relay/internal/coordinator"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
	"github.com/0cv/herdr-mobile-relay/internal/transport"
)

func TestPiEditorControllerOnlyAndTextFreeAudit(t *testing.T) {
	for _, operation := range []string{"get_pi_editor", "send_pi_editor"} {
		metadata, ok := protocol.ClassifyAction(operation)
		if !ok {
			t.Fatal("unknown operation")
		}
		for _, role := range []string{"reader", "controller", ""} {
			for _, authenticated := range []bool{false, true} {
				denied := authorizeAuthenticatedIdentity(transport.AuthenticatedIdentity{Role: role}, authenticated, metadata, "") != nil
				if denied == (authenticated && role == "controller") {
					t.Fatalf("admission: %s %s %v", operation, role, authenticated)
				}
			}
		}
	}
	details := auditWriteDetails(protocol.Inbound{Type: "send_pi_editor", Text: "synthetic-private-draft", ExpectedRevision: "private"})
	if len(details) != 1 || details["text_bytes"] != len("synthetic-private-draft") {
		t.Fatalf("unsafe audit: %#v", details)
	}
}

func TestPiEditorRejectsHiddenInputAndLegacyPaste(t *testing.T) {
	e := newFrameEnv(t, &coordinator.AgentState{PaneID: "pane-1", Agent: "pi", TerminalID: "terminal-1", SessionID: "session", ServerSessionID: protocol.PrimaryServerSessionID, Status: "idle"})
	target := e.target(t, "pane-1")
	e.backend.mu.Lock()
	e.backend.content = "Password:"
	e.backend.mu.Unlock()
	inbound := inboundFromMap(t, frameWithDefaults(map[string]any{"type": "get_pi_editor", "target": target}))
	result := e.server.handlePiEditor(t.Context(), e.client, inbound, func() {})
	if result.OK || result.Phase != "not_started" || len(e.backend.called("PaneProcessInfoFresh")) != 0 {
		t.Fatalf("hidden input: %+v", result)
	}
	response := e.exchange(t, map[string]any{"type": "submit_prompt", "text": "synthetic", "target": target})
	expectCommandResult(t, response, "submit_prompt", false, "not_started", "Update the phone app and use the synced Pi editor")
	if len(e.backend.called("Prompt")) != 0 || len(e.backend.called("SendKeys")) != 0 {
		t.Fatal("legacy terminal fallback was called")
	}
}
