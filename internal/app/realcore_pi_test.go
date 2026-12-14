package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	herdrmobilerelay "github.com/0cv/herdr-mobile-relay"
	"github.com/0cv/herdr-mobile-relay/internal/config"
	"github.com/0cv/herdr-mobile-relay/internal/coordinator"
	"github.com/0cv/herdr-mobile-relay/internal/hc"
	"github.com/0cv/herdr-mobile-relay/internal/hc/hctest"
	"github.com/0cv/herdr-mobile-relay/internal/pibridge"
	"github.com/0cv/herdr-mobile-relay/internal/piintegration"
	"github.com/0cv/herdr-mobile-relay/internal/session"
)

func TestRealCorePiDiscovery(t *testing.T) {
	if os.Getenv("HERDR_RELAY_HC_INTEGRATION") != "1" {
		t.Skip("set HERDR_RELAY_HC_INTEGRATION=1 to run an isolated core")
	}
	if _, err := exec.LookPath("pi"); err != nil {
		t.Skip("pi is not on PATH")
	}
	var root string
	socket, env := hctest.StartCore(t, func(scratch string, env []string) []string {
		root = scratch
		dir := filepath.Join(root, "pi")
		manager := piintegration.New(herdrmobilerelay.PiCommandBridge(), func() []string { return []string{dir} })
		if state := manager.Set(true); !state.Enabled {
			t.Fatalf("install scratch bridge: %+v", state)
		}
		observer := fmt.Sprintf(`import {writeFileSync} from 'node:fs'; export default pi => pi.on('input', event => {writeFileSync(%q, JSON.stringify({text:event.text,source:event.source})); return {action:'handled'};});`, filepath.Join(root, "editor-input.json"))
		if err := os.WriteFile(filepath.Join(root, "editor-observer.mjs"), []byte(observer), 0600); err != nil {
			t.Fatal(err)
		}
		guard := fmt.Sprintf(`import net from 'node:net'; import dns from 'node:dns'; import dgram from 'node:dgram'; import {syncBuiltinESMExports} from 'node:module'; import {writeFileSync} from 'node:fs'; const deny = () => {writeFileSync(%q, 'blocked'); throw new Error('Network forbidden in isolated Pi test');}; const connect = net.Socket.prototype.connect; net.Socket.prototype.connect = function(...args) {const target=args[0]; if (typeof target === 'string' && target.startsWith('/') || target && typeof target === 'object' && typeof target.path === 'string' && target.path.startsWith('/')) return connect.apply(this,args); return deny();}; globalThis.fetch=deny; dns.lookup=deny; dns.resolve=deny; dgram.createSocket=deny; syncBuiltinESMExports();`, filepath.Join(root, "network-attempt"))
		guardPath := filepath.Join(root, "network-guard.mjs")
		if err := os.WriteFile(guardPath, []byte(guard), 0600); err != nil {
			t.Fatal(err)
		}
		isolated := []string{}
		for _, value := range env {
			key, _, _ := strings.Cut(value, "=")
			if key == "PATH" || key == "LANG" || key == "LC_ALL" || key == "TERM" || key == "TMPDIR" || key == "HC_SESSION" || key == "HC_SOCKET" || strings.HasPrefix(key, "XDG_") {
				isolated = append(isolated, value)
			}
		}
		return append(isolated, "HOME="+root, "PI_CODING_AGENT_DIR="+dir, "PI_CODING_AGENT_SESSION_DIR="+filepath.Join(dir, "sessions"), "PI_OFFLINE=1", "PI_TELEMETRY=0", "NODE_OPTIONS=--import="+guardPath)
	})
	instance, err := pibridge.Instance(socket)
	if err != nil {
		t.Fatal(err)
	}
	directory := pibridge.Directory(instance)
	t.Logf("owned bridge directory: %s", directory)
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(directory); !os.IsNotExist(err) {
			t.Errorf("bridge directory remains: %v", err)
		}
	})
	client := hc.New(socket)
	for index, shape := range []string{"shell", "direct"} {
		t.Run(shape, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			sessionID := fmt.Sprintf("00000000-0000-4000-8000-%012d", index+1)
			args := []string{"pi", "--session-id", sessionID, "--offline", "--no-mcp", "--no-approve", "--no-context-files", "--no-tools", "--extension", filepath.Join(root, "editor-observer.mjs")}
			argv := args
			if shape == "shell" {
				argv = []string{"/bin/sh"}
			}
			output, err := hctest.Run(env, append([]string{"run", "--bg", "--json", "--no-parent", "--cwd", root, "--"}, argv...)...)
			if err != nil {
				t.Fatalf("start terminal: %v: %s", err, output)
			}
			var terminal struct {
				Address string `json:"address"`
			}
			if err := json.Unmarshal(output, &terminal); err != nil || terminal.Address == "" {
				t.Fatalf("terminal.run: %s (%v)", output, err)
			}
			address := terminal.Address
			t.Cleanup(func() {
				for _, command := range []string{"kill", "rm"} {
					if output, err := hctest.Run(env, command, address); err != nil {
						t.Errorf("cleanup %s %s: %v: %s", command, address, err, output)
					}
				}
			})
			defer func() {
				output, err := hctest.Run(env, "get", address, "--json")
				t.Logf("terminal.get: %s (error: %v)", output, err)
				entries, err := os.ReadDir(directory)
				names := []string{}
				for _, entry := range entries {
					names = append(names, entry.Name())
				}
				t.Logf("bridge directory %s: %v (error: %v)", directory, names, err)
			}()
			if shape == "shell" {
				if err := client.Prompt(ctx, address, strings.Join(args, " ")); err != nil {
					t.Fatal(err)
				}
			}
			s := &Server{cfg: &config.Config{Backend: "hc", SocketPath: socket}, herdrC: client, sessions: session.NewResolverWithReader(root, nil)}
			a := &coordinator.AgentState{PaneID: address, TerminalID: address, Agent: "pi"}
			var pid, size int
			var discoveryErr error
			deadline := time.Now().Add(30 * time.Second)
			for time.Now().Before(deadline) {
				info, err := client.PaneProcessInfoFresh(ctx, address)
				discoveryErr = err
				if err == nil {
					pid, discoveryErr = foregroundRoot(info, address)
					if discoveryErr == nil {
						s.enrichPiSessions(ctx, []*coordinator.AgentState{a})
						catalog, err := runtimePiCatalog(ctx, client, socket, address, a.Session)
						size, discoveryErr = len(catalog.Commands), err
						if err == nil && size > 0 {
							break
						}
					}
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Logf("Pi pid=%d; session=%s (CLI --session-id); catalog size=%d; error=%v", pid, a.Session, size, discoveryErr)
			if discoveryErr != nil || size == 0 {
				t.Errorf("Pi discovery failed: pid=%d catalog=%d error=%v", pid, size, discoveryErr)
			}
			if a.Session != sessionID {
				t.Fatalf("discovered %q, want %q", a.Session, sessionID)
			}
			s.resolveAgentSessionName(a)
			if !a.ConversationHistoryAvailable || a.SessionID != sessionID || a.AgentSessionID != sessionID {
				t.Fatalf("missing conversation identity: %+v", a)
			}
			inventory, err := client.GetInventory(ctx)
			if err != nil {
				t.Fatal(err)
			}
			listed, agent := false, ""
			for _, pane := range inventory.Panes {
				if pane.ID == address {
					listed, agent = true, pane.Agent
				}
			}
			panes, err := client.PaneList(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, pane := range panes {
				if pane.ID == address {
					agent = pane.Agent
				}
			}
			t.Logf("inventory listed=%t; pane Agent=%q", listed, agent)
			if !listed || agent == "" {
				t.Error("Pi is not listed as an agent in inventory; the phone would not show Pi")
			}
			if shape != "direct" {
				return
			}
			t.Run("synced-editor", func(t *testing.T) {
				e := newFrameEnv(t, &coordinator.AgentState{PaneID: address, TerminalID: address, Agent: "pi", Status: "idle", SessionID: sessionID, ServerSessionID: "primary"})
				e.server.herdrC = client
				e.server.cfg.SocketPath = socket
				target := e.target(t, address)
				snapshot := func() *coordinator.CommandResult {
					inbound := inboundFromMap(t, frameWithDefaults(map[string]any{"type": "get_pi_editor", "pane_id": address, "target": target}))
					return e.server.handlePiEditor(ctx, e.client, inbound, func() {})
				}
				if err := client.SendText(ctx, address, "123456"); err != nil {
					t.Fatal(err)
				}
				var state map[string]any
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
					if result := snapshot(); result.OK {
						state, _ = result.Data.(map[string]any)
						if state["draft"] == "123456" {
							break
						}
					}
					time.Sleep(50 * time.Millisecond)
				}
				if state["draft"] != "123456" {
					t.Fatalf("desktop draft not visible: %+v", state)
				}
				lease := state["lease"].(pibridge.PromptLease)
				stale := inboundFromMap(t, frameWithDefaults(map[string]any{"type": "send_pi_editor", "pane_id": address, "target": target, "request_id": lease.Incarnation + "_stale", "text": "123456abc", "expected_revision": state["revision"], "pi_prompt_lease": lease}))
				if err := client.SendText(ctx, address, "Z"); err != nil {
					t.Fatal(err)
				}
				var changed map[string]any
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
					if result := snapshot(); result.OK {
						changed, _ = result.Data.(map[string]any)
						if changed["draft"] == "123456Z" {
							break
						}
					}
					time.Sleep(50 * time.Millisecond)
				}
				if changed["draft"] != "123456Z" {
					t.Fatalf("changed desktop draft not visible: %+v", changed)
				}
				conflict := e.server.handlePiEditor(ctx, e.client, stale, func() {})
				if conflict.OK || conflict.Phase != "not_started" || conflict.Data.(map[string]any)["draft_conflict"] != true {
					t.Fatalf("stale draft was not refused: %+v", conflict)
				}
				if _, err := os.Stat(filepath.Join(root, "editor-input.json")); !os.IsNotExist(err) {
					t.Fatalf("stale draft submitted input: %v", err)
				}
				state = changed
				lease = state["lease"].(pibridge.PromptLease)
				inbound := inboundFromMap(t, frameWithDefaults(map[string]any{"type": "send_pi_editor", "pane_id": address, "target": target, "request_id": lease.Incarnation + "_fixture", "text": "123456abc", "expected_revision": state["revision"], "pi_prompt_lease": lease}))
				result := e.server.handlePiEditor(ctx, e.client, inbound, func() {})
				if !result.OK || result.Phase != "completed" {
					t.Fatalf("editor submission: %+v", result)
				}
				var input struct{ Text, Source string }
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
					if data, err := os.ReadFile(filepath.Join(root, "editor-input.json")); err == nil && json.Unmarshal(data, &input) == nil {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				if input.Text != "123456abc" || input.Source != "interactive" {
					t.Fatalf("Pi input = %+v", input)
				}
				after := snapshot()
				if !after.OK || after.Data.(map[string]any)["draft"] != "" {
					t.Fatalf("computer editor was not cleared: %+v", after)
				}
				ref := e.uploadAttachment(t, target)
				state = after.Data.(map[string]any)
				lease = state["lease"].(pibridge.PromptLease)
				inbound = inboundFromMap(t, frameWithDefaults(map[string]any{"type": "send_pi_editor", "pane_id": address, "target": target, "request_id": lease.Incarnation + "_attachment", "text": "Review:\nAttachment: " + ref, "expected_revision": state["revision"], "pi_prompt_lease": lease}))
				result = e.server.handlePiEditor(ctx, e.client, inbound, func() {})
				if !result.OK || result.Phase != "completed" {
					t.Fatalf("attachment submission: %+v", result)
				}
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
					if data, err := os.ReadFile(filepath.Join(root, "editor-input.json")); err == nil && json.Unmarshal(data, &input) == nil && strings.HasPrefix(input.Text, "Review:\nAttachment: ") {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				path, found := strings.CutPrefix(input.Text, "Review:\nAttachment: ")
				if !found || path == ref || !filepath.IsAbs(path) {
					t.Fatalf("attachment reference was not resolved: %+v", input)
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != string(framePNG) {
					t.Fatalf("attachment content differs: %v", err)
				}
				if _, err := os.Stat(filepath.Join(root, "network-attempt")); !os.IsNotExist(err) {
					t.Fatalf("isolated Pi attempted network access: %v", err)
				}
			})
		})
	}
}
