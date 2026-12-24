package hc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/0cv/herdr-mobile-relay/internal/herdr"
)

func TestFindNodeLeavesExistingOrUnsetPathAlone(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, env := range [][]string{{"HOME=" + dir, "PATH=" + dir}, {"HOME=" + dir}} {
		cmd := exec.Command("/bin/bash", "-c", nodeProbe, "herdr-node", "/missing/common.sh")
		cmd.Env = env
		output, err := cmd.Output()
		if err != nil || len(output) != 0 {
			t.Fatalf("probe = %q, %v", output, err)
		}
	}
}

func TestFindNodeDoesNotTreatShellFunctionAsExecutable(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("/bin/bash", "-c", nodeProbe, "herdr-node", "/missing/common.sh")
	cmd.Env = []string{"HOME=" + dir, "PATH=" + dir, "BASH_FUNC_node%%=() { :; }"}
	if err := cmd.Run(); err == nil {
		t.Fatal("a shell function was mistaken for an executable")
	}
}

func TestPiEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stdout []byte
		code   int
		want   map[string]string
		fail   bool
	}{
		{name: "node already on path"},
		{name: "add discovered node", stdout: []byte("/core/bin:/usr/bin\x00/home/test/.nvm/current/bin"), want: map[string]string{"PATH": "/core/bin:/usr/bin:/home/test/.nvm/current/bin"}},
		{name: "add discovered node to empty path", stdout: []byte("\x00/home/test/.nvm/current/bin"), want: map[string]string{"PATH": "/home/test/.nvm/current/bin"}},
		{name: "drop empty path entries", stdout: []byte(":/core/bin::/usr/bin:\x00/home/test/bin"), want: map[string]string{"PATH": "/core/bin:/usr/bin:/home/test/bin"}},
		{name: "invalid result", stdout: []byte("not-an-absolute-directory"), fail: true},
		{name: "invalid directory", stdout: []byte("/usr/bin\x00relative"), fail: true},
		{name: "probe failed", code: 1, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(fakeCore(t, 1, func(conn net.Conn, req fakeRequest) {
				if req.Method != "machine.exec" {
					t.Errorf("method = %s", req.Method)
				}
				stdout := tc.stdout
				if stdout == nil {
					stdout = []byte{}
				}
				reply(conn, req.ID, "result", map[string]any{"stdout": stdout, "code": tc.code})
			}))
			c.SetNodeLookupScript("/release/relay/common.sh")
			got, err := c.piEnvironment(func(method string, params map[string]any) (json.RawMessage, error) {
				return c.call(t.Context(), method, params)
			})
			if tc.fail {
				if !errors.Is(err, herdr.ErrNotStarted) {
					t.Fatalf("environment = %v, error = %v", got, err)
				}
			} else if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("environment = %v, error = %v", got, err)
			}
		})
	}
}

func TestPiEnvironmentRejectsRelativeScript(t *testing.T) {
	c := New("")
	c.SetNodeLookupScript("relative/common.sh")
	_, err := c.piEnvironment(func(string, map[string]any) (json.RawMessage, error) {
		t.Fatal("relative script reached Core")
		return nil, nil
	})
	if !errors.Is(err, herdr.ErrNotStarted) {
		t.Fatalf("error = %v", err)
	}
}

func TestPiLaunchPreservesArgvAndCorePath(t *testing.T) {
	var probe net.Conn
	c := New(fakeCore(t, 1, func(conn net.Conn, req fakeRequest) {
		switch req.Method {
		case "machine.exec":
			probe = conn
			if !reflect.DeepEqual(req.Params["env"], map[string]any{"BASH_ENV": ""}) {
				t.Errorf("probe environment = %+v", req.Params["env"])
			}
			reply(conn, req.ID, "result", map[string]any{"stdout": []byte("/core/bin\x00/home/test/node/bin"), "code": 0})
		case "terminal.run":
			if conn != probe {
				t.Error("launch used a different Core connection from the environment probe")
			}
			if !reflect.DeepEqual(req.Params["argv"], []any{"/agents/pi", "--offline"}) || !reflect.DeepEqual(req.Params["env"], map[string]any{"PATH": "/core/bin:/home/test/node/bin"}) {
				t.Errorf("launch parameters = %+v", req.Params)
			}
			reply(conn, req.ID, "result", map[string]any{"address": "t1", "pid": 123, "state": "live"})
		case "terminal.get":
			reply(conn, req.ID, "result", map[string]any{"address": "t1", "pid": 123, "state": "live"})
		case "doc.get":
			reply(conn, req.ID, "result", map[string]any{"value": nil, "version": 0})
		default:
			t.Errorf("method = %s", req.Method)
		}
	}))
	c.SetNodeLookupScript("/release/relay/common.sh")
	pane, _, err := c.LaunchTerminal(context.Background(), []string{"/agents/pi", "--offline"}, "/tmp", "fixture", "", "", false)
	if err != nil || pane == nil {
		t.Fatalf("launch = %v, %v", pane, err)
	}
}

func TestPiLaunchDoesNotReconnectAfterProbe(t *testing.T) {
	c := New(fakeCore(t, 1, func(conn net.Conn, req fakeRequest) {
		if req.Method != "machine.exec" {
			t.Errorf("unexpected method %s", req.Method)
			return
		}
		reply(conn, req.ID, "result", map[string]any{"stdout": []byte("/core/bin\x00/home/test/node/bin"), "code": 0})
		conn.Close()
	}))
	c.SetNodeLookupScript("/release/relay/common.sh")
	pane, _, err := c.LaunchTerminal(t.Context(), []string{"/agents/pi"}, "/tmp", "fixture", "", "", false)
	if pane != nil || err == nil {
		t.Fatalf("launch = %v, %v", pane, err)
	}
}

func TestPiLaunchDoesNotStartAfterProbeFailure(t *testing.T) {
	c := New(fakeCore(t, 1, func(conn net.Conn, req fakeRequest) {
		if req.Method != "machine.exec" {
			t.Errorf("unexpected method %s", req.Method)
			return
		}
		reply(conn, req.ID, "result", map[string]any{"code": 1})
	}))
	c.SetNodeLookupScript("/release/relay/common.sh")
	pane, _, err := c.LaunchTerminal(t.Context(), []string{"/agents/pi"}, "/tmp", "fixture", "", "", false)
	if pane != nil || !errors.Is(err, herdr.ErrNotStarted) || herdr.RefusalCode(err) != "node_runtime_probe_failed" {
		t.Fatalf("launch = %v, %v", pane, err)
	}
}
