package pibridge

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0cv/herdr-mobile-relay/internal/herdr"
)

const EditorCapability = "pi_editor"

const editorSubmitTimeout = 5 * time.Second

var (
	ErrEditorConflict = errors.New("Pi editor changed")
	editorRevision    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type EditorResponse struct {
	PromptLease
	Challenge  string  `json:"challenge"`
	Status     string  `json:"status"`
	Capability string  `json:"capability,omitempty"`
	Draft      *string `json:"draft,omitempty"`
	Revision   string  `json:"revision,omitempty"`
	SentAt     int64   `json:"sent_at,omitempty"`
}

func ValidEditorText(text string, empty bool) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= 100000 && (empty || strings.TrimSpace(text) != "") && strings.IndexFunc(text, func(r rune) bool { return r < 32 && r != '\n' && r != '\t' || r == 127 }) < 0
}

func Editor(ctx context.Context, lease PromptLease, requestID, revision, text string) (EditorResponse, bool, error) {
	return editorExchange(ctx, Directory(lease.Instance), lease, requestID, revision, text)
}

func editorExchange(ctx context.Context, directory string, lease PromptLease, requestID, revision, text string) (EditorResponse, bool, error) {
	var result EditorResponse
	if directory == "" || lease.PID <= 0 || lease.Pane == "" || lease.Session == "" || len(lease.Session) > 2048 || lease.Connection == "" || len(lease.Connection) > 160 || lease.TargetKey == "" || len(lease.TargetKey) > 4096 {
		return result, false, errors.New("missing bridge identity")
	}
	operation := "editor_snapshot"
	if requestID != "" {
		operation = "send_editor"
		if !promptRequestID.MatchString(requestID) || !strings.HasPrefix(requestID, lease.Incarnation+"_") || !ValidEditorText(text, false) || !editorRevision.MatchString(revision) || len(lease.Incarnation) != 36 || len(lease.Token) != 36 {
			return result, false, errors.New("invalid editor request")
		}
	}
	timeout := bridgeRoundTripTimeout
	if requestID != "" {
		timeout = editorSubmitTimeout
	}
	challenge, encoded, err := roundTripWithTimeout(ctx, directory, lease.PID, MaxBytes, timeout, func(challenge string) (any, error) {
		request := map[string]any{"instance": lease.Instance, "pane": lease.Pane, "session": lease.Session, "pid": lease.PID, "challenge": challenge, "operation": operation, "connection": lease.Connection, "target_key": lease.TargetKey}
		if requestID != "" {
			request["incarnation"], request["token"], request["request_id"], request["revision"], request["text"] = lease.Incarnation, lease.Token, requestID, revision, text
		}
		return request, herdr.CheckDispatch(ctx)
	}, &result)
	attempted := requestID != "" && encoded
	if err != nil {
		return result, attempted, err
	}
	if result.Identity != lease.Identity || result.Challenge != challenge || len(result.Incarnation) != 36 {
		return result, attempted, errors.New("bridge identity mismatch")
	}
	if result.Status == "not_started" {
		return result, false, errors.New("Pi editor refused the request")
	}
	if result.Status == "conflict" {
		return result, false, ErrEditorConflict
	}
	if requestID == "" {
		if result.Status != "available" || result.Capability != EditorCapability || result.Connection != lease.Connection || result.TargetKey != lease.TargetKey || len(result.Token) != 36 || result.ExpiresAt <= time.Now().UnixMilli() || result.Draft == nil || !ValidEditorText(*result.Draft, true) || !editorRevision.MatchString(result.Revision) {
			return result, false, errors.New("Pi editor is unavailable")
		}
	} else if (result.Status != "submitted" && result.Status != "unconfirmed") || result.Incarnation != lease.Incarnation || result.SentAt <= 0 {
		return result, attempted, errors.New("invalid Pi editor result")
	}
	return result, attempted, nil
}
