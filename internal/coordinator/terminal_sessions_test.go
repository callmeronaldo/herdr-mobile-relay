package coordinator

import (
	"context"
	"testing"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/herdr"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
)

func TestTerminalSessionsInventory(t *testing.T) {
	client := newFakeBackend()
	client.panes = []herdr.Pane{
		{ID: "agent", Agent: "pi", Status: "idle"},
		{ID: "shared", TerminalID: "t1", TabID: "tab", WorkspaceID: "ws"},
		{ID: "private", TerminalID: "t2", TabID: "private-tab", WorkspaceID: "ws"},
		{ID: "unknown-terminal", TabID: "tab", WorkspaceID: "ws"},
	}
	client.tabs = []herdr.Tab{{ID: "tab", WorkspaceID: "ws", Label: "[mobile] shell"}}
	client.workspaces = []herdr.Workspace{{ID: "ws"}}
	state := testState()
	poller := NewPoller(client, state, time.Second, testLogger())
	// The fake can return plain panes in GetInventory as well. Check that
	// enabling sharing still requires an explicit tab label and identity.
	poller.SetTerminalSessions(true)
	poller.poll(context.Background())
	shared, ok := state.Agent("shared")
	if !ok || !shared.Shell || shared.Status != "terminal" || shared.Name != "shell" {
		t.Fatalf("shared shell = %+v", shared)
	}
	if len(state.Snapshot()) != 2 {
		t.Fatalf("unexpected inventory: %+v", state.Snapshot())
	}
	if state.CommitEvent("shared", "blocked", time.Now().UnixMilli()) {
		t.Fatal("shell accepted an agent status event")
	}
	client.panes[1].Agent = "pi"
	client.panes[1].Status = "idle"
	poller.poll(context.Background())
	active, ok := state.Agent("shared")
	if !ok || active.Shell || active.Generation == shared.Generation {
		t.Fatalf("shell to agent switch did not invalidate the old target: %+v", active)
	}
	client.panes[1].Agent = ""
	client.tabs[0].Label = "private"
	poller.commitEventTopology(context.Background(), herdr.TopologySnapshot{Tabs: []herdr.Tab{{ID: "tab", WorkspaceID: "ws", Label: "[mobile] shell"}}}, state.RevisionCounter())
	if _, ok := state.Agent("shared"); ok {
		t.Fatal("renamed private shell was still advertised")
	}
}

func TestCoreTerminalShareLabel(t *testing.T) {
	client := newFakeBackend()
	client.panes = []herdr.Pane{
		{ID: "shell", TerminalID: "t1", WorkspaceID: "ws", TabID: "tab", MobileLabel: "[mobile] shell"},
		{ID: "private", TerminalID: "t2", WorkspaceID: "ws", TabID: "tab"},
	}
	client.workspaces = []herdr.Workspace{{ID: "ws"}}
	client.tabs = []herdr.Tab{{ID: "tab", WorkspaceID: "ws", Label: "Ordinary tab"}}
	state := testState()
	poller := NewPoller(client, state, time.Second, testLogger())
	poller.SetTerminalSessions(true)
	poller.poll(context.Background())
	shell, ok := state.Agent("shell")
	if !ok || !shell.Shell || shell.Name != "shell" || len(state.Snapshot()) != 1 {
		t.Fatalf("unexpected native-label inventory: %+v", state.Snapshot())
	}
	client.panes[0].MobileLabel = ""
	poller.poll(context.Background())
	if _, ok := state.Agent("shell"); ok {
		t.Fatal("removed native label did not revoke sharing")
	}
}

func TestTerminalCreateUsesNativeTab(t *testing.T) {
	env := newLaunchEnv(t, "pi")
	client := newLaunchFake()
	state := testState()
	state.CommitPoll(nil, []herdr.Workspace{{ID: "ws"}}, state.BeginPoll())
	d := NewDispatcher(client, state, nil, testLogger())
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	d.lifecycle = &Lifecycle{herdr: client, home: env.home}
	result := d.HandleTerminalCreate(context.Background(), "create", "ws", env.cwd, "shell")
	if !result.OK {
		t.Fatalf("create failed: %+v", result)
	}
	calls := client.callsTo("TabCreate")
	if len(calls) != 1 || calls[0].Args[0] != "ws" || calls[0].Args[1] != env.cwd || calls[0].Args[2] != "[mobile] shell" {
		t.Fatalf("tab creation = %+v", calls)
	}
	if client.count("StartAgent") != 0 || client.count("PaneRun") != 0 {
		t.Fatal("terminal creation launched an agent or program")
	}
	for _, request := range []struct{ cwd, name, workspace string }{
		{env.home, "shell", "ws"}, {env.cwd, "invalid name", "ws"}, {env.cwd, "shell", "missing"},
	} {
		if d.HandleTerminalCreate(context.Background(), "invalid", request.workspace, request.cwd, request.name).OK {
			t.Fatalf("invalid request accepted: %+v", request)
		}
	}
	if client.count("TabCreate") != 1 {
		t.Fatal("invalid request created a tab")
	}
}

func TestTerminalInputReusesPaneOperations(t *testing.T) {
	client := newFakeBackend()
	state := testState()
	state.CommitInventory([]*AgentState{{PaneID: "shell", TerminalID: "t1", Shell: true, Status: "terminal"}}, 0)
	d := NewDispatcher(client, state, nil, testLogger())
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	for _, input := range []protocol.Inbound{
		{Type: "send_terminal_text", PaneID: "shell", Text: "echo ready", RequestID: "text"},
		{Type: "send_keys", PaneID: "shell", Keys: []string{"Enter"}, RequestID: "enter"},
		{Type: "agent_stop", PaneID: "shell", RequestID: "close"},
	} {
		if result := d.Handle(context.Background(), input); !result.OK {
			t.Fatalf("%s: %+v", input.Type, result)
		}
	}
	if client.count("SendInput") != 1 || client.count("SendKeys") != 1 || client.count("StopPane") != 1 || client.count("Prompt") != 0 {
		t.Fatalf("unexpected operations: %+v", client.recorded())
	}
}
