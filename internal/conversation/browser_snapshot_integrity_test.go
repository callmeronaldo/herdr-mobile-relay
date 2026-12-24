package conversation

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSingleFileSnapshotValidationConcurrency(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source.jsonl")
	if err := os.WriteFile(path, []byte("header\nmessage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := captureFileSource(Location{Path: path, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer source.close()
	sum, err := fileContentDigest(t.Context(), source.file, 0, source.end, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	digest := hex.EncodeToString(sum[:])
	browser := newTestBrowser(t, NewReader(root), DefaultBrowserOptions())
	entered := make(chan struct{}, maxSingleFileChecks)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	setBrowserObserver(browser, "source_read", func(browserObservation) {
		entered <- struct{}{}
		<-release
	})
	results := make(chan error, maxSingleFileChecks)
	for range maxSingleFileChecks {
		go func() { results <- browser.validateSingleFileSnapshot(t.Context(), source, digest) }()
	}
	for range maxSingleFileChecks {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("validation did not reach the barrier")
		}
	}
	if err := browser.validateSingleFileSnapshot(t.Context(), source, digest); !errors.Is(err, errSnapshotValidationBusy) {
		t.Fatalf("saturated validation = %v, want busy", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := browser.validateSingleFileSnapshot(ctx, source, digest); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled validation = %v", err)
	}
	unblock()
	for range maxSingleFileChecks {
		if err := <-results; err != nil {
			t.Fatalf("admitted validation = %v", err)
		}
	}
	setBrowserObserver(browser, "source_read", nil)
	if err := browser.validateSingleFileSnapshot(t.Context(), source, digest); err != nil {
		t.Fatalf("validation slot was not released: %v", err)
	}
	started := make(chan struct{})
	resume := make(chan struct{})
	setBrowserObserver(browser, "source_read", func(browserObservation) {
		close(started)
		<-resume
	})
	ctx, stop := context.WithCancel(t.Context())
	go func() { results <- browser.validateSingleFileSnapshot(ctx, source, digest) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		stop()
		close(resume)
		t.Fatal("cancelled validation did not start")
	}
	stop()
	close(resume)
	if err := <-results; !errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight cancellation = %v", err)
	}
	setBrowserObserver(browser, "source_read", nil)
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
	if err := browser.validateSingleFileSnapshot(t.Context(), source, digest); !errors.Is(err, context.Canceled) {
		t.Fatalf("validation after shutdown = %v", err)
	}
}

func TestSingleFileSnapshotValidationReadsOnlyCapturedPrefix(t *testing.T) {
	reader, home := testReader(t)
	path := filepath.Join(home, ".claude", "projects", "-work", testSessionID+".jsonl")
	writeRows(t, path,
		map[string]any{"type": "user", "uuid": "u1", "message": map[string]any{"content": "first"}},
		map[string]any{"type": "assistant", "uuid": "a1", "message": map[string]any{"content": strings.Repeat("x", 70*1024)}},
		map[string]any{"type": "user", "uuid": "u2", "message": map[string]any{"content": "last"}},
	)
	options := DefaultBrowserOptions()
	options.RecentBytes = 1
	browser := newTestBrowser(t, reader, options)
	scope := BrowseScope{Provider: "claude", CWD: "/work", SessionID: testSessionID}
	latest, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Limit: 1})
	if err != nil || latest.NextCursor == "" {
		t.Fatalf("latest = %+v, err = %v", latest, err)
	}
	preparing, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Cursor: latest.NextCursor, Limit: 1})
	if err != nil || preparing.NextCursor == "" {
		t.Fatalf("preparing = %+v, err = %v", preparing, err)
	}
	ready := waitForReadySnapshot(t, browser, scope, preparing.NextCursor, 1)
	if ready.NextCursor == "" {
		t.Fatal("snapshot has no older page")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var validationBytes int64
	setBrowserObserver(browser, "validation_read", func(observation browserObservation) {
		validationBytes += observation.bytes
	})
	defer setBrowserObserver(browser, "validation_read", nil)
	page, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Cursor: ready.NextCursor, Limit: 1})
	if err != nil || page.State != BrowseReady {
		t.Fatalf("snapshot page = %+v, err = %v", page, err)
	}
	if validationBytes != info.Size() {
		t.Fatalf("validation read %d bytes, want only the captured prefix %d", validationBytes, info.Size())
	}
}

func TestSingleFileSnapshotValidatesCapturedContent(t *testing.T) {
	for _, test := range []struct {
		name       string
		rewrite    bool
		append     bool
		busy       bool
		wantChange bool
	}{
		{name: "unchanged"},
		{name: "append", append: true},
		{name: "retry after validation capacity is busy", busy: true},
		{name: "same-size rewrite with equal metadata", rewrite: true, wantChange: true},
		{name: "rewrite followed by append", rewrite: true, append: true, wantChange: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader, home := testReader(t)
			path := filepath.Join(home, ".claude", "projects", "-work", testSessionID+".jsonl")
			writeRows(t, path,
				map[string]any{"type": "user", "uuid": "u1", "message": map[string]any{"content": "first"}},
				map[string]any{"type": "assistant", "uuid": "a1", "message": map[string]any{"content": strings.Repeat("x", 70*1024) + "original" + strings.Repeat("y", 70*1024)}},
				map[string]any{"type": "user", "uuid": "u2", "message": map[string]any{"content": "last"}},
			)
			options := DefaultBrowserOptions()
			options.RecentBytes = 1
			browser := newTestBrowser(t, reader, options)
			scope := BrowseScope{Provider: "claude", CWD: "/work", SessionID: testSessionID}
			latest, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Limit: 1})
			if err != nil || latest.NextCursor == "" {
				t.Fatalf("latest = %+v, err = %v", latest, err)
			}
			preparing, err := browser.ReadPage(t.Context(), BrowseRequest{Scope: scope, Cursor: latest.NextCursor, Limit: 1})
			if err != nil || preparing.NextCursor == "" {
				t.Fatalf("preparing = %+v, err = %v", preparing, err)
			}
			ready := waitForReadySnapshot(t, browser, scope, preparing.NextCursor, 1)
			if ready.NextCursor == "" {
				t.Fatal("snapshot has no older page")
			}
			if test.rewrite {
				original, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				position := strings.Index(string(original), "original")
				rewritten := strings.Replace(string(original), "original", "rewriten", 1)
				if len(rewritten) != len(original) || position < 64*1024 || position >= len(original)-64*1024 {
					t.Fatal("rewrite must be equal-size and outside the source head and tail")
				}
				if err := os.WriteFile(path, []byte(rewritten), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if test.append {
				if err := appendRows(path, map[string]any{"type": "assistant", "uuid": "a2", "message": map[string]any{"content": "new"}}); err != nil {
					t.Fatal(err)
				}
			}
			if test.rewrite && !test.append {
				cursor, err := decodeBrowseCursor(browser.key, ready.NextCursor, normalizeBrowseScope(scope))
				if err != nil {
					t.Fatal(err)
				}
				job := browser.job(cursor.JobID)
				if job == nil {
					t.Fatal("snapshot job missing")
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				// Simulate a filesystem returning the same metadata for the rewrite.
				job.mu.Lock()
				job.source.info = info
				job.validatedSize = info.Size()
				job.validatedModTime = info.ModTime().UnixNano()
				job.validatedChangeToken = fileChangeToken(info)
				job.mu.Unlock()
			}
			if test.busy {
				for range maxSingleFileChecks {
					browser.singleFileChecks <- struct{}{}
				}
			}
			page, err := browser.ReadPage(context.Background(), BrowseRequest{Scope: scope, Cursor: ready.NextCursor, Limit: 1})
			if err != nil {
				t.Fatal(err)
			}
			if test.busy {
				for range maxSingleFileChecks {
					<-browser.singleFileChecks
				}
				if page.ReasonCode != "index_busy" || page.Error == nil || !page.Error.Retryable || len(page.Entries) != 0 {
					t.Fatalf("busy snapshot = %+v", page)
				}
				page, err = browser.ReadPage(context.Background(), BrowseRequest{Scope: scope, Cursor: ready.NextCursor, Limit: 1})
				if err != nil {
					t.Fatal(err)
				}
			}
			if test.wantChange {
				if page.ReasonCode != "source_changed" || len(page.Entries) != 0 {
					t.Fatalf("rewritten snapshot = %+v", page)
				}
			} else if page.State != BrowseReady || page.Mode != BrowseSnapshot || len(page.Entries) != 1 || page.ReasonCode != "" {
				t.Fatalf("unchanged snapshot = %+v", page)
			}
		})
	}
}
