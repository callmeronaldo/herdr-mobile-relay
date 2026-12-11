package app

import (
	"testing"

	"github.com/0cv/herdr-mobile-relay/internal/coordinator"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
	"github.com/0cv/herdr-mobile-relay/internal/transport"
)

func TestTerminalSessionAuthorization(t *testing.T) {
	s := testServer()
	s.state.CommitInventory([]*coordinator.AgentState{{PaneID: "shell", TerminalID: "t1", Shell: true, Status: "terminal"}}, 0)
	agent, _ := s.state.Agent("shell")
	target := agent.TargetRef()
	reader := transport.AuthenticatedIdentity{Role: string(protocol.RoleReader)}
	controller := transport.AuthenticatedIdentity{Role: string(protocol.RoleController)}
	for _, operation := range []string{"terminal_create", "send_terminal_text", "send_keys", "agent_stop"} {
		action, ok := protocol.ClassifyAction(operation)
		if !ok || authorizeAuthenticatedIdentity(reader, true, action, "") == nil || authorizeAuthenticatedIdentity(controller, true, action, "") != nil {
			t.Fatalf("unexpected roles for %s", operation)
		}
	}
	for _, operation := range []string{"read_pane", "send_terminal_text", "send_keys", "agent_stop"} {
		inbound := protocol.Inbound{Type: operation, PaneID: "shell", Target: &target}
		if validateExactPaneTarget(s.state, inbound, true) != nil || validateExactPaneTarget(s.state, inbound, false) == nil {
			t.Fatalf("unexpected target authorization for %s", operation)
		}
	}
	for _, operation := range []string{"submit_prompt", "agent_clear", "respond", "upload_begin"} {
		if validateExactPaneTarget(s.state, protocol.Inbound{Type: operation, PaneID: "shell", Target: &target}, true) == nil {
			t.Fatalf("agent-only action accepted: %s", operation)
		}
	}
	s.state.CommitInventory(nil, s.state.RevisionCounter())
	if validateExactPaneTarget(s.state, protocol.Inbound{Type: "read_pane", PaneID: "shell", Target: &target}, true) == nil {
		t.Fatal("unshared terminal target accepted")
	}
}
