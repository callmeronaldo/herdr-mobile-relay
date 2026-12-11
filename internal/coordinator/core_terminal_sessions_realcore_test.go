package coordinator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/hc"
	"github.com/0cv/herdr-mobile-relay/internal/hc/hctest"
	"github.com/0cv/herdr-mobile-relay/internal/herdr"
	"github.com/0cv/herdr-mobile-relay/internal/protocol"
)

func TestCoreSharedTerminalRealCore(t *testing.T) {
	var home, cwd string
	socket, env := hctest.StartCore(t, func(root string, env []string) []string {
		home = filepath.Join(root, "home")
		cwd = filepath.Join(home, "project")
		if err := os.MkdirAll(cwd, 0700); err != nil {
			t.Fatal(err)
		}
		config := filepath.Join(root, "config", "herdr-core")
		if err := os.MkdirAll(config, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config, "config.toml"), []byte("shell = [\"/bin/sh\"]\nnotes = false\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return env
	})
	client := hc.New(socket)
	state := testState()
	d := NewDispatcher(client, state, nil, testLogger())
	d.lifecycle = &Lifecycle{herdr: client, home: home}
	defer d.Close(context.Background())
	poller := NewPoller(client, state, time.Second, testLogger())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	private, _, err := client.LaunchTerminal(ctx, []string{"/bin/sh"}, cwd, "private", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	poller.poll(ctx)
	result := d.HandleTerminalCreate(ctx, "create", private.WorkspaceID, cwd, "shared")
	if !result.OK {
		t.Fatalf("create: %+v", result)
	}
	paneID := result.Data.(map[string]any)["pane_id"].(string)
	pane, err := client.PaneGet(ctx, paneID)
	if err != nil || pane.MobileLabel != "[mobile] shared" || pane.WorkspaceID != private.WorkspaceID {
		t.Fatalf("created pane: %+v, %v", pane, err)
	}
	poller.poll(ctx)
	if len(state.Snapshot()) != 0 {
		t.Fatal("shells advertised without opt-in")
	}
	poller.SetTerminalSessions(true)
	poller.poll(ctx)
	shared, ok := state.Agent(paneID)
	if !ok || !shared.Shell || len(state.Snapshot()) != 1 {
		t.Fatalf("unexpected shared inventory: %+v", state.Snapshot())
	}
	for _, request := range []protocol.Inbound{
		{Type: "send_terminal_text", PaneID: paneID, RequestID: "text", Text: "printf '%s-%s\\n' mobile ready"},
		{Type: "send_keys", PaneID: paneID, RequestID: "enter", Keys: []string{"Enter"}},
	} {
		if result := d.Handle(ctx, request); !result.OK {
			t.Fatalf("%s: %+v", request.Type, result)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		read, err := client.ReadPane(ctx, paneID, 30, "text")
		if err == nil && strings.Contains(string(read.Content), "mobile-ready") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("terminal output not observed: %q, %v", read.Content, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if output, err := hctest.Run(env, "label", paneID, "herdr.mobile-relay="); err != nil {
		t.Fatalf("unshare: %v: %s", err, output)
	}
	poller.poll(ctx)
	if _, ok := state.Agent(paneID); ok {
		t.Fatal("unshared terminal still in inventory")
	}
	if output, err := hctest.Run(env, "label", paneID, "herdr.mobile-relay=[mobile] shared"); err != nil {
		t.Fatalf("share: %v: %s", err, output)
	}
	poller.poll(ctx)
	if current, ok := state.Agent(paneID); !ok || current.Generation == shared.Generation {
		t.Fatal("re-shared terminal retained stale target generation")
	}
	if result := d.Handle(ctx, protocol.Inbound{Type: "agent_stop", PaneID: paneID, RequestID: "close"}); !result.OK {
		t.Fatalf("close: %+v", result)
	}
	if _, err := client.PaneGet(ctx, paneID); !herdr.IsPaneNotFound(err) {
		t.Fatalf("closed terminal is still live: %v", err)
	}
	if _, err := client.PaneGet(ctx, private.ID); err != nil {
		t.Fatalf("unrelated terminal was affected: %v", err)
	}
}
