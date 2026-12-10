package app

import "strings"

// A text patch is relative to the preceding acknowledged batch, not a snapshot.
// Keep short messages as full entries to avoid spending more on metadata.
type conversationTextPatch struct {
	ID        string `json:"id"`
	BaseBytes int    `json:"base_bytes"`
	Append    string `json:"append"`
}

func appendConversationText(id, previous, current string) (conversationTextPatch, bool) {
	if !strings.HasPrefix(id, "live:") || len(previous) < 256 || len(current) > 64*1024 || len(current) <= len(previous) || !strings.HasPrefix(current, previous) {
		return conversationTextPatch{}, false
	}
	return conversationTextPatch{ID: id, BaseBytes: len(previous), Append: current[len(previous):]}, true
}
