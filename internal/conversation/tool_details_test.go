package conversation

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestToolDetailsProjection(t *testing.T) {
	var cache ToolDetailCache
	scope := BrowseScope{Provider: "pi", PaneID: "pane", SessionID: "session", Generation: 1}
	full := ToolActivity{ID: "read", Name: "read", Input: `{"path":"src/中文.cpp"}`, Output: strings.Repeat("中文🙂 line\n", 300), State: "completed", Truncated: true}
	question := ToolActivity{ID: "question", Name: "AskUserQuestion", Input: strings.Repeat("question", 300)}
	edit := ToolActivity{ID: "edit", Name: "edit", Input: `{"path":"a.cpp"}`, Output: "done", Diff: &EditDiff{Kind: "edit", Path: "a.cpp", Added: 1, Removed: 1, Text: strings.Repeat("+line\n", 200)}}
	short := ToolActivity{Name: "bash", Input: `{"command":"pwd"}`, Output: "/tmp"}
	entries := []Entry{{ID: "entry", Role: "assistant", Text: "answer", Tools: []ToolActivity{full, question, edit, short}}}
	projection := cache.Summarize(scope, entries)
	if !reflect.DeepEqual(entries[0].Tools, []ToolActivity{full, question, edit, short}) {
		t.Fatal("mutated original entry")
	}
	if projection[0].Text != "answer" || !reflect.DeepEqual(projection[0].Tools[1], question) || !reflect.DeepEqual(projection[0].Tools[3], short) {
		t.Fatal("non-deferred data changed")
	}
	for _, idx := range []int{0, 2} {
		summary := projection[0].Tools[idx]
		if summary.DetailRef == "" || summary.Input != "" || summary.Output != "" || summary.Diff != nil || summary.Summary == "" {
			t.Fatalf("summary=%+v", summary)
		}
		raw, ok := cache.Get(scope, summary.DetailRef)
		if !ok {
			t.Fatal("missing details")
		}
		want, _ := json.Marshal(entries[0].Tools[idx])
		if !bytes.Equal(raw, want) {
			t.Fatal("detail differs")
		}
		changed := scope
		changed.Generation++
		if _, ok := cache.Get(changed, summary.DetailRef); ok {
			t.Fatal("cross generation disclosure")
		}
		changed = scope
		changed.SessionID = "other"
		if _, ok := cache.Get(changed, summary.DetailRef); ok {
			t.Fatal("cross session disclosure")
		}
		changed = scope
		changed.PaneID = "other"
		if _, ok := cache.Get(changed, summary.DetailRef); ok {
			t.Fatal("cross pane disclosure")
		}
	}
	repeated := cache.Summarize(scope, entries)
	if !reflect.DeepEqual(projection, repeated) || len(cache.items) != 2 {
		t.Fatal("unstable ref / duplicate payload")
	}
	full.Output += "new"
	next := cache.Summarize(scope, []Entry{{ID: "entry", Tools: []ToolActivity{full}}})[0].Tools[0]
	if next.DetailRef == projection[0].Tools[0].DetailRef {
		t.Fatal("changed payload retained old ref")
	}
	if _, ok := cache.Get(scope, projection[0].Tools[0].DetailRef); !ok {
		t.Fatal("old immutable snapshot was overwritten")
	}
}

func TestToolDetailsLRUAndConcurrentAccess(t *testing.T) {
	var cache ToolDetailCache
	scope := BrowseScope{PaneID: "pane"}
	first := cache.put(scope, []byte("first"))
	keep := cache.put(scope, []byte("keep"))
	// Test count limit without allocating huge payloads.
	for i := 0; i < toolDetailCacheCount-1; i++ {
		if _, ok := cache.Get(scope, keep); !ok {
			t.Fatal("recent item evicted")
		}
		cache.put(scope, []byte(fmt.Sprintf("item-%d", i)))
	}
	if _, ok := cache.Get(scope, first); ok || len(cache.items) != toolDetailCacheCount {
		t.Fatal("count budget not enforced")
	}
	// Test byte budget and concurrent deduplication.
	var wg sync.WaitGroup
	for i := 0; i < 36; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			data := []byte(fmt.Sprintf("%02d%s", n, strings.Repeat("a", 1024*1024)))
			ref := cache.put(scope, data)
			cache.Get(scope, ref)
		}(i)
	}
	wg.Wait()
	if cache.bytes > toolDetailCacheBytes || len(cache.items) > toolDetailCacheCount {
		t.Fatal("cache exceeds limit")
	}
}

// Uses actual Pi projector frames supplied by the offline cross-language test.
func TestToolDetailsWireFixture(t *testing.T) {
	input, output := os.Getenv("HERDR_TOOL_WIRE_INPUT"), os.Getenv("HERDR_TOOL_WIRE_OUTPUT")
	if input == "" || output == "" {
		t.Skip("offline tool fixture not requested")
	}
	type frame struct {
		Kind           string   `json:"kind"`
		SourceRevision string   `json:"source_revision"`
		Sequence       uint64   `json:"sequence"`
		Entries        []Entry  `json:"entries"`
		Remove         []string `json:"remove"`
		State          string   `json:"state"`
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	var frames []frame
	if err = json.Unmarshal(raw, &frames); err != nil {
		t.Fatal(err)
	}
	var cache ToolDetailCache
	scope := BrowseScope{Provider: "pi", PaneID: "pane", SessionID: "fixture"}
	details := map[string]json.RawMessage{}
	result := struct {
		Frames                                                           []frame                    `json:"frames"`
		Details                                                          map[string]json.RawMessage `json:"details"`
		OriginalBytes, SummaryBytes, OriginalGzipBytes, SummaryGzipBytes int
		OneDetailGzipBytes, LastBatchDetailsGzipBytes                    int
	}{Details: details}
	size := func(action string, data any) (int, int) {
		plain, err := json.Marshal(map[string]any{"type": "command_result", "action": action, "ok": true, "phase": "streaming", "request_id": "fixture", "data": data})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		if _, err = w.Write(plain); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		compressed := len(plain)
		if len(plain) >= 1024 && buf.Len() < compressed {
			compressed = buf.Len()
		}
		return len(plain), compressed
	}
	for _, f := range frames {
		a, b := size("get_conversation_updates", f)
		result.OriginalBytes += a
		result.OriginalGzipBytes += b
		f.Entries = cache.Summarize(scope, f.Entries)
		a, b = size("get_conversation_updates", f)
		result.SummaryBytes += a
		result.SummaryGzipBytes += b
		for _, entry := range f.Entries {
			for _, tool := range entry.Tools {
				if tool.DetailRef != "" {
					data, ok := cache.Get(scope, tool.DetailRef)
					if !ok {
						t.Fatal("missing detail")
					}
					details[tool.DetailRef] = data
				}
			}
		}
		result.Frames = append(result.Frames, f)
	}
	seen := map[string]bool{}
	for _, entry := range result.Frames[len(result.Frames)-1].Entries {
		for _, tool := range entry.Tools {
			if tool.DetailRef == "" || seen[tool.DetailRef] {
				continue
			}
			seen[tool.DetailRef] = true
			_, compressed := size("get_conversation_tool_detail", details[tool.DetailRef])
			if result.OneDetailGzipBytes == 0 {
				result.OneDetailGzipBytes = compressed
			}
			result.LastBatchDetailsGzipBytes += compressed
		}
	}
	if result.SummaryBytes >= result.OriginalBytes || result.SummaryGzipBytes >= result.OriginalGzipBytes {
		t.Fatal("summary did not reduce data")
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0600); err != nil {
		t.Fatal(err)
	}
}
