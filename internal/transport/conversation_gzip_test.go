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

func TestReadPayloadGzipPolicy(t *testing.T) {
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
		{"workspace file", conversationGzipFixture("workspace_file", strings.Repeat("source line\n", 300)), true, true},
		{"workspace diff", conversationGzipFixture("workspace_git_diff", strings.Repeat("+ changed line\n", 300)), true, true},
		{"write action", conversationGzipFixture("workspace_create", strings.Repeat("workspace", 1000)), true, false},
		{"handshake", []byte(`{"type":"e2ee_server_finish","credential_secret":"` + strings.Repeat("x", 2000) + `"}`), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := compressReadPayload(tc.data, tc.enabled)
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
		Name   string
		Text   string
		Type   string
		Action string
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
		var raw []byte
		switch f.Type {
		case "pane_content":
			raw, _ = json.Marshal(map[string]any{"type": f.Type, "content": f.Text, "no_echo": false})
		case "pane_delta":
			raw, _ = json.Marshal(map[string]any{"type": f.Type, "segments": []any{map[string]any{"text": f.Text}}, "no_echo": false})
		case "activity_history":
			raw, _ = json.Marshal(map[string]any{"type": f.Type, "activities": f.Text})
		default:
			action := f.Action
			if action == "" {
				action = "workspace_file"
			}
			raw = conversationGzipFixture(action, f.Text)
		}
		compressed := compressReadPayload(raw, true)
		results = append(results, record{f.Name, base64.StdEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(compressed)})
	}
	// Random bytes hex/base64 still have encoding redundancy; verify exact round trip too.
	noise := make([]byte, 4096)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	raw := conversationGzipFixture("get_conversation_updates", base64.StdEncoding.EncodeToString(noise))
	encoded := compressReadPayload(raw, true)
	results = append(results, record{"random base64", base64.StdEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(encoded)})
	b, err = json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPaneReadPayloadGzipPolicy(t *testing.T) {
	content, _ := json.Marshal(map[string]any{
		"type": "pane_content", "content": strings.Repeat("terminal output\n", 300), "no_echo": false,
	})
	delta, _ := json.Marshal(map[string]any{
		"type": "pane_delta", "segments": []any{map[string]any{"text": strings.Repeat("changed output\n", 300)}}, "no_echo": false,
	})
	secret, _ := json.Marshal(map[string]any{
		"type": "pane_content", "content": strings.Repeat("secret prompt\n", 300), "no_echo": true,
	})
	activity, _ := json.Marshal(map[string]any{
		"type": "activity_history", "activities": strings.Repeat("activity item\n", 300),
	})
	unchanged, _ := json.Marshal(map[string]any{
		"type": "pane_unchanged", "no_echo": false, "interaction": strings.Repeat("choice ", 500),
	})
	for _, tc := range []struct {
		name           string
		data           []byte
		wantCompressed bool
	}{
		{name: "pane content", data: content, wantCompressed: true},
		{name: "pane delta", data: delta, wantCompressed: true},
		{name: "no echo pane", data: secret, wantCompressed: false},
		{name: "activity history", data: activity, wantCompressed: true},
		{name: "unchanged metadata", data: unchanged, wantCompressed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := compressReadPayload(tc.data, true)
			compressed := len(got) < len(tc.data)
			if compressed != tc.wantCompressed {
				t.Fatalf("compressed = %v, want %v", compressed, tc.wantCompressed)
			}
			if !compressed {
				if !bytes.Equal(got, tc.data) {
					t.Fatal("excluded payload changed")
				}
				return
			}
			r, err := gzip.NewReader(bytes.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := io.ReadAll(r)
			_ = r.Close()
			if err != nil || !bytes.Equal(decoded, tc.data) {
				t.Fatalf("round trip failed: %v", err)
			}
		})
	}
}
