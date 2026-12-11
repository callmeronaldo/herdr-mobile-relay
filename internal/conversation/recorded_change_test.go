package conversation

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileRangeObservedBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source")
	content := bytes.Repeat([]byte("0123456789"), 30000)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, bounds := range [][2]int64{{0, 0}, {3, 8}, {0, 256 * 1024}, {7, int64(len(content))}} {
		var output bytes.Buffer
		var observed int64
		err := writeFileRangeObserved(t.Context(), file, bounds[0], bounds[1], &output, nil, func(n int64) error {
			observed += n
			return nil
		})
		if err != nil || observed != bounds[1]-bounds[0] || !bytes.Equal(output.Bytes(), content[bounds[0]:bounds[1]]) {
			t.Fatalf("range %v: read %d bytes, err = %v", bounds, observed, err)
		}
	}
	if err := writeFileRangeObserved(t.Context(), file, 1, 0, &bytes.Buffer{}, nil, nil); err == nil {
		t.Fatal("invalid range succeeded")
	}
	failure := errors.New("checkpoint failed")
	if err := writeFileRangeObserved(t.Context(), file, 0, 1, &bytes.Buffer{}, func() error { return failure }, nil); !errors.Is(err, failure) {
		t.Fatalf("checkpoint error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := writeFileRangeObserved(ctx, file, 0, 1, &bytes.Buffer{}, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v", err)
	}
}

func TestRecordedContentTokenRejectsEqualMetadataRewrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source.jsonl")
	original := []byte("header\n" + strings.Repeat("x", defaultRecentBytes) + "\nbefore\n")
	rewritten := []byte(strings.Replace(string(original), "before", "after!", 1))
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := captureFileSource(Location{Path: path, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer source.close()
	for _, start := range []int64{0, source.end - defaultRecentBytes} {
		before, err := recordedFileChangeToken(t.Context(), source, start)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, rewritten, 0o600); err != nil {
			t.Fatal(err)
		}
		// Reuse the same captured FileInfo to simulate equal metadata.
		after, err := recordedFileChangeToken(t.Context(), source, start)
		if err != nil || after == before {
			t.Fatalf("rewrite token unchanged for range starting at %d: %v", start, err)
		}
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		restored, err := recordedFileChangeToken(t.Context(), source, start)
		if err != nil || restored != before {
			t.Fatalf("unchanged content did not retain its token: %v", err)
		}
	}
	start := source.end - defaultRecentBytes
	before, err := recordedFileChangeToken(t.Context(), source, start)
	if err != nil {
		t.Fatal(err)
	}
	older := append([]byte(nil), original...)
	older[len("header\n")] = 'y'
	if err := os.WriteFile(path, older, 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := recordedFileChangeToken(t.Context(), source, start)
	if err != nil || after != before {
		t.Fatalf("rewrite outside recent range changed the token: %v", err)
	}
	var readBytes int64
	_, err = fileContentDigest(t.Context(), source.file, start, source.end, nil, func(n int64) error {
		readBytes += n
		return nil
	})
	if err != nil || readBytes != defaultRecentBytes {
		t.Fatalf("recent digest read %d bytes: %v", readBytes, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := recordedFileChangeToken(ctx, source, 0); err == nil {
		t.Fatal("cancelled content check succeeded")
	}
}

func TestPiRecordedChangeTokenOnEqualFilesystemMetadata(t *testing.T) {
	reader, home := testReader(t)
	path := filepath.Join(home, ".pi", "agent", "sessions", "--work--", "fixture.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte("{\"type\":\"session\",\"id\":\"fixture\"}\n{\"type\":\"message\",\"content\":\"before\"}\n")
	rewritten := []byte(strings.Replace(string(original), "before", "after!", 1))
	scope := BrowseScope{Provider: "pi", CWD: "/work", SessionID: path}
	checkRecordedChangeOnMetadataCollision(t, reader, path, scope, original, rewritten)
}

func checkRecordedChangeOnMetadataCollision(t *testing.T, reader *Reader, path string, scope BrowseScope, original, rewritten []byte) {
	t.Helper()
	for range 1000 {
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		before, err := reader.ChangeToken(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		oldInfo := statFile(t, path)
		if err := os.WriteFile(path, rewritten, 0o600); err != nil {
			t.Fatal(err)
		}
		info := statFile(t, path)
		if oldInfo.Size() != info.Size() || oldInfo.ModTime() != info.ModTime() || fileChangeToken(oldInfo) != fileChangeToken(info) {
			continue
		}
		after, err := reader.ChangeToken(t.Context(), scope)
		if err != nil || after == before {
			t.Fatalf("recorded change was missed: %v", err)
		}
		return
	}
	t.Skip("filesystem did not report identical metadata during the test")
}
