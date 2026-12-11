package conversation

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/0cv/herdr-mobile-relay/internal/agentkind"
	"golang.org/x/crypto/blake2b"
)

func (r *Reader) ChangeToken(ctx context.Context, scope BrowseScope) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	kind := agentkind.Of(scope.Provider)
	switch kind {
	case agentkind.OpenCode:
		databases, _ := r.openCode.databases()
		return sqliteChangeToken(databases), nil
	case agentkind.Hermes:
		databases, _ := r.hermes.databases()
		return sqliteChangeToken(databases), nil
	case agentkind.Agy:
		return sqliteChangeToken(r.agy.databasePaths(scope.SessionID)), nil
	}
	if IsKimi(scope.Provider) {
		return r.kimiChangeToken(ctx, scope)
	}
	location := r.LocateWithProject(scope.Provider, ProjectContext{CWD: scope.CWD, ForegroundCWD: scope.ForegroundCWD}, scope.SessionID)
	if kind == agentkind.OMO {
		location, _, _ = r.locateOMO(scope.CWD, scope.SessionID)
	}
	if location.Path == "" {
		return "", nil
	}
	digest := sha256.New()
	if kind == agentkind.Claude {
		chain, err := resolveClaudeChain(ctx, location, scope.SessionID)
		if err != nil {
			return "", err
		}
		fmt.Fprintln(digest, chain.IncompleteReason)
		for _, segment := range chain.Segments {
			fmt.Fprintln(digest, segment.Location.Path, segment.FileRevision, segment.CapturedEnd, segment.SourceModTime, segment.SourceChangeToken, segment.FooterDigest)
		}
		return fmt.Sprintf("%x", digest.Sum(nil)), nil
	}
	source, err := captureFileSource(location)
	if err != nil {
		return "", err
	}
	defer source.close()
	if kind == agentkind.Pi {
		return recordedFileChangeToken(ctx, source, max(0, source.end-defaultRecentBytes))
	}
	fmt.Fprintln(digest, location.Path, source.revision, source.end, source.info.ModTime().UnixNano(), fileChangeToken(source.info))
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func recordedFileChangeToken(ctx context.Context, source fileSource, start int64) (string, error) {
	content, err := fileContentDigest(ctx, source.file, start, source.end, nil, nil)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	fmt.Fprintln(digest, source.path, source.revision, source.end, source.info.ModTime().UnixNano(), fileChangeToken(source.info))
	_, _ = digest.Write(content[:])
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func fileContentDigest(ctx context.Context, file *os.File, start, end int64, checkpoint func() error, observe func(int64) error) ([32]byte, error) {
	var result [32]byte
	if file == nil {
		return result, errors.New("conversation source is closed")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	digest, err := blake2b.New256(nil)
	if err != nil {
		return result, err
	}
	if err := writeFileRangeObserved(ctx, file, start, end, digest, checkpoint, observe); err != nil {
		return result, err
	}
	copy(result[:], digest.Sum(nil))
	return result, nil
}

func sqliteChangeToken(databases []string) string {
	digest := sha256.New()
	for _, database := range databases {
		for _, path := range []string{database, database + "-wal"} {
			info, err := os.Stat(path)
			if err != nil {
				fmt.Fprintln(digest, path, "unavailable")
				continue
			}
			fmt.Fprintln(digest, path, fileIdentity(info), info.Size(), info.ModTime().UnixNano(), fileChangeToken(info))
		}
		fmt.Fprintln(digest, walIndexHeader(database))
	}
	return fmt.Sprintf("%x", digest.Sum(nil))
}
