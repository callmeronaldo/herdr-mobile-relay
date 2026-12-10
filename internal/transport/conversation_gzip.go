package transport

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
)

const readPayloadGzipMinBytes = 1024

// compressReadPayload compresses large, read-only payloads before encryption.
// Each message is an independent Gzip member; credentials, writes, and secret
// terminal frames are deliberately excluded.
func compressReadPayload(data []byte, enabled bool) []byte {
	if !enabled || len(data) < readPayloadGzipMinBytes {
		return data
	}
	var envelope struct {
		Type   string `json:"type"`
		Action string `json:"action"`
		OK     bool   `json:"ok"`
		NoEcho bool   `json:"no_echo"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return data
	}
	switch envelope.Type {
	case "command_result":
		if !envelope.OK || !compressibleReadAction(envelope.Action) {
			return data
		}
	case "pane_content", "pane_delta", "pane_unchanged":
		if envelope.NoEcho {
			return data
		}
	case "activity_history":
		// Read-only activity snapshots can be large, but are independent of
		// the command-result path used by workspace and conversation reads.
	default:
		return data
	}

	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		return data
	}
	if err := w.Close(); err != nil || buf.Len() >= len(data) {
		return data
	}
	return buf.Bytes()
}

func compressibleReadAction(action string) bool {
	switch action {
	case "get_conversation_history", "get_conversation_updates", "get_conversation_tool_detail",
		"list_directories", "workspace_tree", "workspace_file",
		"workspace_git_status", "workspace_git_diff":
		return true
	default:
		return false
	}
}
