package transport

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func conversationGzipFixture(action, text string) []byte {
	data, _ := json.Marshal(map[string]any{"type": "command_result", "action": action, "ok": true, "phase": "streaming", "request_id": "fixture", "data": map[string]string{"text": text}})
	return data
}

func TestConversationGzipPolicy(t *testing.T) {
	raw := conversationGzipFixture("get_conversation_history", strings.Repeat("code 中文🙂\n", 300))
	for _, tc := range []struct {
		name                string
		data                []byte
		enabled, compressed bool
	}{
		{"negotiated", raw, true, true}, {"old client", raw, false, false},
		{"tool detail", conversationGzipFixture("get_conversation_tool_detail", strings.Repeat("code 中文🙂\n", 300)), true, true},
		{"small", conversationGzipFixture("get_conversation_updates", "hello"), true, false},
		{"credentials", conversationGzipFixture("device_list", strings.Repeat("secret", 1000)), true, false},
		{"handshake", []byte(`{"type":"e2ee_server_finish","credential_secret":"` + strings.Repeat("x", 2000) + `"}`), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := compressConversationPayload(tc.data, tc.enabled)
			if !tc.compressed {
				if !bytes.Equal(got, tc.data) {
					t.Fatal("unexpected compression")
				}
				return
			}
			if len(got) >= len(tc.data) {
				t.Fatal("no reduction")
			}
			r, err := gzip.NewReader(bytes.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			decoded, err := io.ReadAll(r)
			if err != nil || !bytes.Equal(decoded, tc.data) {
				t.Fatal("gzip round trip", err)
			}
		})
	}
}

// Real project files are passed by the offline cross-language harness.
func TestConversationGzipWireFixture(t *testing.T) {
	input, output := os.Getenv("HERDR_GZIP_INPUT"), os.Getenv("HERDR_GZIP_OUTPUT")
	if input == "" || output == "" {
		t.Skip("offline fixture not requested")
	}
	var fixtures []struct {
		Name string
		Text string
	}
	b, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &fixtures); err != nil {
		t.Fatal(err)
	}
	type record struct {
		Name    string `json:"name"`
		Raw     string `json:"raw"`
		Encoded string `json:"encoded"`
	}
	var results []record
	for _, f := range fixtures {
		raw := conversationGzipFixture("get_conversation_updates", f.Text)
		compressed := compressConversationPayload(raw, true)
		results = append(results, record{f.Name, base64.StdEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(compressed)})
	}
	// Random bytes hex/base64 still have encoding redundancy; verify exact round trip too.
	noise := make([]byte, 4096)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	raw := conversationGzipFixture("get_conversation_updates", base64.StdEncoding.EncodeToString(noise))
	encoded := compressConversationPayload(raw, true)
	results = append(results, record{"random base64", base64.StdEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(encoded)})
	b, err = json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, b, 0600); err != nil {
		t.Fatal(err)
	}
}
