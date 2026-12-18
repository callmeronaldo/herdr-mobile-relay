package pibridge

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func editorEndpoint(t *testing.T, change func(*EditorResponse)) (string, PromptLease) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	lease := PromptLease{Identity: Identity{Instance: strings.Repeat("a", 64), Pane: "pane", Session: "session", PID: os.Getpid()}, Incarnation: strings.Repeat("b", 36), Token: strings.Repeat("c", 36), Connection: "connection", TargetKey: "target"}
	path := filepath.Join(dir, fmtPID(lease.PID)+".sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			func() {
				defer conn.Close()
				var req map[string]any
				if json.NewDecoder(conn).Decode(&req) != nil {
					return
				}
				response := EditorResponse{PromptLease: lease, Challenge: req["challenge"].(string), Status: "submitted", SentAt: time.Now().UnixMilli()}
				if req["operation"] == "editor_snapshot" {
					draft := "desktop"
					response.Status, response.Capability, response.ExpiresAt = "available", EditorCapability, time.Now().Add(15*time.Second).UnixMilli()
					response.Draft, response.Revision = &draft, strings.Repeat("d", 64)
				}
				if change != nil {
					change(&response)
				}
				_ = json.NewEncoder(conn).Encode(response)
			}()
		}
	}()
	return dir, lease
}

func TestPiEditorSnapshotAndNativeSubmit(t *testing.T) {
	dir, lease := editorEndpoint(t, nil)
	state, attempted, err := editorExchange(context.Background(), dir, lease, "", "", "")
	if err != nil || attempted || state.Draft == nil || *state.Draft != "desktop" {
		t.Fatalf("snapshot: %+v %v", state, err)
	}
	result, attempted, err := editorExchange(context.Background(), dir, lease, lease.Incarnation+"_request", state.Revision, "desktop mobile")
	if err != nil || !attempted || result.Status != "submitted" {
		t.Fatalf("send: %+v %v", result, err)
	}
}

func TestPiEditorConflictAndInvalidIdentity(t *testing.T) {
	dir, lease := editorEndpoint(t, func(r *EditorResponse) { r.Status = "conflict" })
	_, attempted, err := editorExchange(context.Background(), dir, lease, lease.Incarnation+"_request", strings.Repeat("d", 64), "mobile")
	if attempted || !errors.Is(err, ErrEditorConflict) {
		t.Fatalf("conflict: attempted=%v err=%v", attempted, err)
	}
	dir, lease = editorEndpoint(t, func(r *EditorResponse) { r.PID++ })
	if _, _, err := editorExchange(context.Background(), dir, lease, "", "", ""); err == nil {
		t.Fatal("accepted wrong process")
	}
	for _, text := range []string{"", " ", "\x1b[A", string([]byte{0xff}), strings.Repeat("x", 100001)} {
		if ValidEditorText(text, false) {
			t.Fatalf("accepted invalid text %q", text)
		}
	}
	if !ValidEditorText("界\nAttachment: /synthetic/file", false) {
		t.Fatal("rejected normal text")
	}
}
