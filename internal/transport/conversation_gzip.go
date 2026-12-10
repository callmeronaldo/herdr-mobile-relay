package transport

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
)

const conversationGzipMinBytes = 1024

// Compress only conversation read responses, before encryption. Each message
// has its own dictionary; authentication and other commands are never compressed.
func compressConversationPayload(data []byte, enabled bool) []byte {
	if !enabled || len(data) < conversationGzipMinBytes {
		return data
	}
	var envelope struct {
		Type   string `json:"type"`
		Action string `json:"action"`
		OK     bool   `json:"ok"`
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Type != "command_result" || !envelope.OK ||
		(envelope.Action != "get_conversation_history" && envelope.Action != "get_conversation_updates" && envelope.Action != "get_conversation_tool_detail") {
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
