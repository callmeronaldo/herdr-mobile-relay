package hc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0cv/herdr-mobile-relay/internal/hc/hctest"
	"github.com/0cv/herdr-mobile-relay/internal/herdr"
)

func TestLaunchLayoutRealCore(t *testing.T) {
	var cwd string
	socket, _ := hctest.StartCore(t, func(root string, env []string) []string { cwd = root; return env })
	c := New(socket)
	pane, _, err := c.LaunchTerminal(t.Context(), []string{"/bin/sleep", "120"}, cwd, "requested", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	root := func(id, terminal string) map[string]any {
		return map[string]any{"id": id, "type": "block", "content": map[string]string{"terminal": terminal}}
	}
	value := map[string]any{"active": pane.WorkspaceID, "spaces": []any{map[string]any{
		"id": pane.WorkspaceID, "name": "Project", "folder": cwd, "active": pane.TabID,
		"tabs": []any{map[string]any{"id": "before", "name": "Before", "root": root("p0", "other")},
			map[string]any{"id": pane.TabID, "name": "", "focused": "p1", "root": root("p1", pane.ID)}},
	}}}
	if _, err := c.call(t.Context(), "doc.set", map[string]any{"name": "herdr-app", "version": 0, "value": value}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		tabs, err := c.TabList(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(tabs) == 2 && tabs[1].Label == "requested" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("tab not named: %+v", tabs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	type launched struct {
		pane *herdr.Pane
		err  error
	}
	done := make(chan launched, 1)
	go func() {
		replacement, _, err := c.LaunchTerminal(t.Context(), []string{"/bin/sleep", "120"}, cwd, "replacement", pane.WorkspaceID, pane.TabID, false)
		done <- launched{replacement, err}
	}()
	var replacement herdr.Pane
	deadline = time.Now().Add(time.Second)
	for replacement.ID == "" {
		panes, err := c.PaneList(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range panes {
			if p.ID != pane.ID {
				replacement = p
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("replacement not launched")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := c.editTab(t.Context(), pane.TabID, func(tabs []map[string]json.RawMessage, index int) error {
		tabs[index]["root"], _ = json.Marshal(map[string]any{"id": "split", "type": "row", "children": []any{root("p1", pane.ID), root("p2", replacement.ID)}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err != nil || result.pane.TabID != pane.TabID {
		t.Fatalf("replacement=%+v err=%v", result.pane, result.err)
	}
	if err := c.StopPane(t.Context(), pane.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.editTab(t.Context(), pane.TabID, func(tabs []map[string]json.RawMessage, index int) error {
		tabs[index]["root"], _ = json.Marshal(root("p2", replacement.ID))
		tabs[index]["focused"], _ = json.Marshal("p2")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tabs, err := c.TabList(t.Context())
	if err != nil || len(tabs) != 2 || tabs[1].ID != pane.TabID || tabs[1].Label != "requested" {
		t.Fatalf("replacement layout=%+v err=%v", tabs, err)
	}
	if err := c.StopPane(t.Context(), replacement.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPiLaunchFindsNodeRealCore(t *testing.T) {
	var cwd, agent, received, shellMarker string
	socket, _ := hctest.StartCore(t, func(root string, env []string) []string {
		cwd = root
		tools := filepath.Join(root, "tools")
		nodeDir := filepath.Join(root, "home", ".nvm", "current", "bin")
		for _, dir := range []string{tools, nodeDir, filepath.Join(root, "agents")} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"ls", "sort", "tail", "sleep"} {
			path, err := exec.LookPath(name)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path, filepath.Join(tools, name)); err != nil {
				t.Fatal(err)
			}
		}
		received = filepath.Join(root, "received")
		shellMarker = filepath.Join(root, "shell-profile-ran")
		bashEnv := filepath.Join(root, "bash-env")
		if err := os.WriteFile(bashEnv, []byte("printf ran > '"+shellMarker+"'\nPATH=/invalid\n"), 0600); err != nil {
			t.Fatal(err)
		}
		node := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v22.19.0; exit; fi\nprintf '\\033]7501;state=idle:app=pi\\007'\nIFS= read -r line\nprintf '%s' \"$line\" > '" + received + "'\nexec sleep 120\n"
		if err := os.WriteFile(filepath.Join(nodeDir, "node"), []byte(node), 0700); err != nil {
			t.Fatal(err)
		}
		agent = filepath.Join(root, "agents", "pi")
		if err := os.WriteFile(agent, []byte("#!/usr/bin/env node\n"), 0700); err != nil {
			t.Fatal(err)
		}
		filtered := env[:0]
		for _, value := range env {
			if !strings.HasPrefix(value, "PATH=") && !strings.HasPrefix(value, "NVM_DIR=") && !strings.HasPrefix(value, "BASH_ENV=") {
				filtered = append(filtered, value)
			}
		}
		return append(filtered, "PATH="+tools, "BASH_ENV="+bashEnv)
	})
	client := New(socket)
	script, err := filepath.Abs("../../relay/common.sh")
	if err != nil {
		t.Fatal(err)
	}
	client.SetNodeLookupScript(script)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, withPrompt := range []bool{false, true} {
		pane, ready, err := client.LaunchTerminal(ctx, []string{agent}, cwd, "pi-fixture", "", "", withPrompt)
		if err != nil || pane == nil || (withPrompt && !ready) {
			t.Fatalf("withPrompt=%t: pane=%+v ready=%t err=%v", withPrompt, pane, ready, err)
		}
		if withPrompt {
			if err := client.Prompt(ctx, pane.ID, "hello"); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				data, err := os.ReadFile(received)
				if err == nil && string(data) == "hello" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("prompt was not received: %q (%v)", data, err)
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
		if err := client.StopPane(ctx, pane.ID); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := client.call(ctx, "machine.exec", map[string]any{"argv": []string{"/bin/bash", "-c", "command -v node >/dev/null"}, "env": map[string]string{"BASH_ENV": ""}})
	var check struct {
		Code *int `json:"code"`
	}
	if err != nil || json.Unmarshal(raw, &check) != nil || check.Code == nil || *check.Code != 1 {
		t.Fatalf("Core PATH changed: %s, %v", raw, err)
	}
	if _, err := os.Stat(shellMarker); !os.IsNotExist(err) {
		t.Fatalf("probe sourced BASH_ENV: %v", err)
	}
}

func TestRealPiLaunchFindsNode(t *testing.T) {
	pi, err := exec.LookPath("pi")
	if err != nil {
		t.Skip("pi is not on PATH")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH")
	}
	var cwd string
	socket, _ := hctest.StartCore(t, func(root string, env []string) []string {
		cwd = root
		tools := filepath.Join(root, "tools")
		nodeDir := filepath.Join(root, "home", ".nvm", "current", "bin")
		for _, dir := range []string{tools, nodeDir} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"ls", "sort", "tail", "git", "sh", "bash", "dirname", "uname", "stty"} {
			if path, err := exec.LookPath(name); err == nil {
				if err := os.Symlink(path, filepath.Join(tools, name)); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := os.Symlink(node, filepath.Join(nodeDir, "node")); err != nil {
			t.Fatal(err)
		}
		filtered := env[:0]
		for _, value := range env {
			if !strings.HasPrefix(value, "PATH=") && !strings.HasPrefix(value, "NVM_DIR=") && !strings.HasPrefix(value, "PI_") {
				filtered = append(filtered, value)
			}
		}
		return append(filtered, "PATH="+tools, "PI_CODING_AGENT_DIR="+filepath.Join(root, "pi"), "PI_OFFLINE=1", "PI_TELEMETRY=0")
	})
	client := New(socket)
	script, err := filepath.Abs("../../relay/common.sh")
	if err != nil {
		t.Fatal(err)
	}
	client.SetNodeLookupScript(script)
	for _, waitReady := range []bool{false, true} {
		name := "without-prompt"
		if waitReady {
			name = "ready-for-prompt"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			pane, ready, err := client.LaunchTerminal(ctx, []string{pi, "--offline", "--no-mcp", "--no-approve", "--no-context-files"}, cwd, "real-pi", "", "", waitReady)
			if pane != nil {
				t.Cleanup(func() { _ = client.StopPane(context.Background(), pane.ID) })
			}
			if err != nil || pane == nil || (waitReady && !ready) {
				t.Fatalf("Pi launch = %+v, %t, %v", pane, ready, err)
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				observed, err := client.PaneGet(ctx, pane.ID)
				if err == nil && observed.Agent == "pi" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("Pi identity = %+v, %v", observed, err)
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}

func TestLaunchEarlyExitRealCore(t *testing.T) {
	var cwd string
	socket, _ := hctest.StartCore(t, func(root string, env []string) []string { cwd = root; return env })
	client := New(socket)
	for _, waitReady := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		pane, ready, err := client.LaunchTerminal(ctx, []string{"/bin/sh", "-c", "exit 127"}, cwd, "exit-fixture", "", "", waitReady)
		cancel()
		var exited *herdr.AgentExitedError
		if pane == nil || pane.ID == "" || ready || !errors.As(err, &exited) || exited.ExitCode == nil || *exited.ExitCode != 127 {
			t.Fatalf("waitReady=%t: pane=%+v ready=%t err=%v", waitReady, pane, ready, err)
		}
	}
}

func TestLaunchRealCore(t *testing.T) {
	var cwd string
	socket, _ := hctest.StartCore(t, func(root string, env []string) []string { cwd = root; return env })
	c := New(socket)
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	pane, ready, err := c.LaunchTerminal(ctx, []string{"/bin/sleep", "120"}, cwd, "launch-fixture", "", "", true)
	if err != nil || pane == nil || ready {
		t.Fatalf("launch = %v %v %v", pane, ready, err)
	}
	raw, err := c.terminalCall(t.Context(), "terminal.get", pane.ID, map[string]any{})
	var launched terminal
	if err != nil || json.Unmarshal(raw, &launched) != nil || launched.Labels["herdr.seen"] != "" || launched.Labels["herdr.space"] != pane.WorkspaceID || launched.Labels["herdr.tab"] != pane.TabID {
		t.Fatalf("terminal=%s err=%v", raw, err)
	}
	panes, err := c.PaneList(t.Context())
	if err != nil || len(panes) != 1 || panes[0].ID != pane.ID || panes[0].Name != "launch-fixture" {
		t.Fatalf("panes=%+v err=%v", panes, err)
	}
	gotCwd, _ := filepath.EvalSymlinks(panes[0].Cwd)
	wantCwd, _ := filepath.EvalSymlinks(cwd)
	if gotCwd != wantCwd {
		t.Fatalf("cwd=%s want=%s", gotCwd, wantCwd)
	}
	spaces, err := c.WorkspaceList(t.Context())
	if err != nil || len(spaces) != 1 || spaces[0].ID != pane.WorkspaceID {
		t.Fatalf("spaces=%+v err=%v", spaces, err)
	}
	tabs, err := c.TabList(t.Context())
	if err != nil || len(tabs) != 1 || tabs[0].ID != pane.TabID {
		t.Fatalf("tabs=%+v err=%v", tabs, err)
	}
	replacement, ready, err := c.LaunchTerminal(t.Context(), []string{"/bin/sh", "-c", "printf '\\033]7501;state=idle:app=fixture\\007'; exec /bin/sleep 120"}, cwd, "replacement", pane.WorkspaceID, "", true)
	if err != nil || replacement.ID == pane.ID || !ready {
		t.Fatalf("replacement=%+v err=%v", replacement, err)
	}
	if err := c.StopPane(t.Context(), pane.ID); err != nil {
		t.Fatal(err)
	}
	panes, err = c.PaneList(t.Context())
	if err != nil || len(panes) != 1 || panes[0].ID != replacement.ID {
		t.Fatalf("after kill=%+v err=%v", panes, err)
	}
	if err := c.StopPane(t.Context(), replacement.ID); err != nil {
		t.Fatal(err)
	}
}
