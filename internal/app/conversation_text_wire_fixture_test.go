package app

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// This fixture test deliberately uses only the standard library and the same
// production suffix generator. It is runnable when the full Go toolchain is unavailable.
func TestConversationTextWireFixture(t *testing.T) {
	inputPath := os.Getenv("HERDR_TEXT_WIRE_INPUT")
	if inputPath == "" {
		t.Skip("offline Pi fixture not requested")
	}
	type entry struct {
		ID        string `json:"id"`
		Role      string `json:"role"`
		Timestamp string `json:"timestamp,omitempty"`
		Text      string `json:"text,omitempty"`
		Truncated bool   `json:"truncated,omitempty"`
	}
	type batch struct {
		Kind           string                  `json:"kind"`
		SubscriptionID string                  `json:"subscription_id"`
		Revision       string                  `json:"source_revision"`
		Sequence       uint64                  `json:"sequence"`
		Entries        []entry                 `json:"entries"`
		Remove         []string                `json:"remove"`
		State          string                  `json:"state"`
		Capabilities   json.RawMessage         `json:"capabilities"`
		TextPatches    []conversationTextPatch `json:"text_patches,omitempty"`
	}
	type scenario struct {
		Name   string  `json:"name"`
		Frames []batch `json:"frames"`
	}
	type result struct {
		Name             string  `json:"name"`
		FullBytes        int     `json:"full_bytes"`
		DeltaBytes       int     `json:"delta_bytes"`
		FullBinaryBytes  int     `json:"full_binary_bytes"`
		DeltaBinaryBytes int     `json:"delta_binary_bytes"`
		Patches          int     `json:"patches"`
		Frames           []batch `json:"frames"`
		Original         []batch `json:"original"`
	}
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	var scenarios []scenario
	if err := json.Unmarshal(raw, &scenarios); err != nil {
		t.Fatal(err)
	}
	// Model the existing command_result JSON envelope and AES-GCM frame length.
	// AES-GCM adds a 16-byte tag; the existing JSON codec uses unpadded base64url.
	size := func(b batch) (int, int) {
		envelope, err := json.Marshal(map[string]any{"type": "command_result", "request_id": "01234567-89ab-cdef-0123-456789abcdef", "action": "get_conversation_updates", "ok": true, "phase": "completed", "error": "", "pane_id": "pane", "data": b})
		if err != nil {
			t.Fatal(err)
		}
		ciphertextLen := len(envelope) + 16
		outer, err := json.Marshal(map[string]any{"type": "e2ee", "version": 2, "sequence": b.Sequence, "ciphertext": strings.Repeat("A", base64.RawURLEncoding.EncodedLen(ciphertextLen))})
		if err != nil {
			t.Fatal(err)
		}
		return len(outer), 10 + ciphertextLen
	}
	results := make([]result, 0, len(scenarios))
	for _, sc := range scenarios {
		r := result{Name: sc.Name, Original: sc.Frames}
		var previous batch
		for _, b := range sc.Frames {
			b.SubscriptionID = "fixture-sub"
			if b.Entries == nil {
				b.Entries = []entry{}
			}
			if b.Remove == nil {
				b.Remove = []string{}
			}
			a, binary := size(b)
			r.FullBytes += a
			r.FullBinaryBytes += binary
			next := b
			next.Entries = make([]entry, 0, len(b.Entries))
			for _, e := range b.Entries {
				patched := false
				if b.Kind == "batch" && previous.Kind == "batch" && b.Revision == previous.Revision && b.Sequence == previous.Sequence+1 && e.Role == "assistant" {
					for _, old := range previous.Entries {
						if old.ID != e.ID || old.Role != e.Role || old.Timestamp != e.Timestamp || old.Truncated != e.Truncated {
							continue
						}
						if p, ok := appendConversationText(e.ID, old.Text, e.Text); ok {
							next.TextPatches = append(next.TextPatches, p)
							r.Patches++
							patched = true
						}
						break
					}
				}
				if !patched {
					next.Entries = append(next.Entries, e)
				}
			}
			a, binary = size(next)
			r.DeltaBytes += a
			r.DeltaBinaryBytes += binary
			r.Frames = append(r.Frames, next)
			previous = b
		}
		if r.Patches == 0 || r.FullBytes <= r.DeltaBytes {
			t.Fatalf("no bandwidth improvement for %s", sc.Name)
		}
		t.Logf("%s: %d frames, %d patches, JSON encrypted full=%d delta=%d; hypothetical binary full=%d delta=%d", sc.Name, len(sc.Frames), r.Patches, r.FullBytes, r.DeltaBytes, r.FullBinaryBytes, r.DeltaBinaryBytes)
		results = append(results, r)
	}
	data, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("HERDR_TEXT_WIRE_OUTPUT"), data, 0600); err != nil {
		t.Fatal(err)
	}
}
