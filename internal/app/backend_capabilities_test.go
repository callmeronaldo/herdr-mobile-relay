package app

import (
	"context"
	"slices"
	"testing"

	"github.com/0cv/herdr-mobile-relay/internal/hc"
	"github.com/0cv/herdr-mobile-relay/internal/herdr"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
	"github.com/0cv/herdr-mobile-relay/internal/rex"
)

func TestCoreBackendCapabilities(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := testServer()
	s.cfg.Backend = "hc"
	want := s.effectiveCapabilitiesFor(herdr.ServerStatus{})
	want = append(want, "interrupt_turn", "agent_launch", "tab_rename", "tab_reorder", "pane_realtime_delta", "manual_terminal_input", "secret_input", "workspace_rename", "workspace_reorder", "workspace_reorder_block")
	status := hc.New("/nonexistent/core.sock").CapabilityStatus()
	if status.Product != "" {
		t.Fatalf("core product = %q", status.Product)
	}
	got := s.effectiveCapabilitiesFor(status)
	if !slices.Contains(got, "conversation_edit_diffs") {
		t.Fatal("core did not advertise edit previews")
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("capabilities = %v, want %v", got, want)
	}
}

func TestSharedTerminalCapabilities(t *testing.T) {
	s := testServer()
	s.cfg.Backend = "hc"
	status := hc.New("/nonexistent/core.sock").CapabilityStatus()
	if slices.Contains(s.effectiveCapabilitiesFor(status), "terminal_sessions") {
		t.Fatal("terminal sharing was enabled by default")
	}
	s.cfg.TerminalSessions = true
	if !slices.Contains(s.effectiveCapabilitiesFor(status), "terminal_sessions") {
		t.Fatal("Core did not advertise opted-in terminal sharing")
	}
	s.cfg.Backend = "rex"
	if slices.Contains(s.effectiveCapabilitiesFor(status), "terminal_sessions") {
		t.Fatal("unsupported backend advertised terminal sharing")
	}
}

func TestRexDoesNotAdvertiseStopTurn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := testServer()
	s.cfg.Backend = "rex"
	if slices.Contains(s.effectiveCapabilitiesFor(rex.New("/nonexistent/rex.sock").CapabilityStatus()), "interrupt_turn") {
		t.Fatal("Rex advertised Stop turn")
	}
}

func TestTUIBackendCapabilities(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HERDR_RELAY_INSTALLED_SERVICE", "")
	s := testServer()
	client := herdr.NewClient("/nonexistent/herdr", t.TempDir()+"/missing.sock")
	defer client.Close()
	want := []string{
		"attention_classification", "clear_activities",
		"directory_browser", "workspace_management", "worktree_management",
		"structured_questions", "slash_commands",
		"conversation_history", "conversation_activity", "conversation_stream", "conversation_tool_details", "conversation_edit_diffs", "workspace_inspection",
		"semantic_input", "manual_terminal_input", "secret_input", "invitation_qr", "paging_keys",
		"tab_rename", "agent_launch", "workspace_rename", "workspace_reorder",
	}
	for _, capability := range s.effectiveCapabilitiesFor(herdr.ServerStatus{}) {
		if !slices.Contains(protocol.Capabilities, capability) {
			want = append(want, capability)
		}
	}
	slices.Sort(want)
	assertCapabilities := func(stage string) {
		t.Helper()
		status := client.CapabilityStatus()
		if status.Product != "" {
			t.Fatalf("TUI product = %q", status.Product)
		}
		got := s.effectiveCapabilitiesFor(status)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s capabilities = %v, want %v", stage, got, want)
		}
	}
	assertCapabilities("construction")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client.RunCapabilityRefresh(ctx, 0)
	assertCapabilities("failed refresh")
	client.InvalidateLiveCapabilities()
	assertCapabilities("invalidation")
	installPiService(t, s.home, "rex")
	if slices.Contains(s.effectiveCapabilitiesFor(client.CapabilityStatus()), "pi_integration") {
		t.Fatal("foreground relay inherited Pi integration from the TUI backend")
	}
}
