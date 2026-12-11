package conversation

import (
	"bytes"
	"os"
	"testing"

	"github.com/0cv/herdr-mobile-relay/internal/agentroots"
)

func TestKimiRecordedChangeTokenOnEqualFilesystemMetadata(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv(agentroots.KimiCodeListEnv, root)
	t.Setenv("KIMI_CODE_HOME", "")
	cwd, id := "/fixture/kimi-change", "session_change"
	original := []byte("{\"type\":\"metadata\",\"protocol_version\":\"1.5\"}\n" +
		"{\"type\":\"context.append_message\",\"message\":{\"role\":\"assistant\",\"content\":\"before\"}}\n")
	rewritten := bytes.Replace(original, []byte("before"), []byte("after!"), 1)
	path := kimiFixture(t, root, kimiWorkspaceKey(cwd), id, cwd, "Fixture", 1, original)
	scope := BrowseScope{Provider: "kimi", CWD: cwd, SessionID: id}
	checkRecordedChangeOnMetadataCollision(t, NewReader(home), path, scope, original, rewritten)
}

func TestKimiCacheRejectsEqualMetadataRewrite(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv(agentroots.KimiCodeListEnv, root)
	t.Setenv("KIMI_CODE_HOME", "")
	cwd, id := "/fixture/kimi-change", "session_change"
	original := []byte("{\"type\":\"metadata\",\"protocol_version\":\"1.5\"}\n" +
		"{\"type\":\"context.append_message\",\"message\":{\"role\":\"user\",\"content\":\"first\"}}\n" +
		"{\"type\":\"context.append_message\",\"message\":{\"role\":\"assistant\",\"content\":\"before\"}}\n")
	rewritten := bytes.Replace(original, []byte("before"), []byte("after!"), 1)
	path := kimiFixture(t, root, kimiWorkspaceKey(cwd), id, cwd, "Fixture", 1, original)
	browser := newTestBrowser(t, NewReader(home), DefaultBrowserOptions())
	scope := BrowseScope{Provider: "kimi", CWD: cwd, SessionID: id}
	first, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Limit: 1})
	if err != nil || len(first.Entries) != 1 || first.Entries[0].Text != "before" || first.NextCursor == "" || browser.kimiProjection == nil {
		t.Fatalf("first page = %+v, err = %v", first, err)
	}
	if err := os.WriteFile(path, rewritten, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a filesystem reporting identical timestamps across the rewrite.
	browser.kimiProjection.modified = info.ModTime().UnixNano()
	browser.kimiProjection.changed = fileChangeToken(info)
	changed, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Limit: 1})
	if err != nil || len(changed.Entries) != 1 || changed.Entries[0].Text != "after!" || changed.SourceRevision == first.SourceRevision {
		t.Fatalf("rewritten page = %+v, err = %v", changed, err)
	}
	stale, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Cursor: first.NextCursor, Limit: 1})
	if err != nil || stale.ReasonCode != "source_changed" {
		t.Fatalf("old cursor = %+v, err = %v", stale, err)
	}
}
