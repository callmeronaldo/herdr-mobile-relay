package conversation

import (
	"container/list"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
)

const (
	toolDetailMinBytes   = 512
	toolDetailCacheBytes = 32 * 1024 * 1024
	toolDetailCacheCount = 8192
)

type toolDetailKey struct {
	scope BrowseScope
	ref   string
}

type toolDetailRecord struct {
	key  toolDetailKey
	data json.RawMessage
}

// ToolDetailCache retains the exact bounded payloads omitted from wire replies.
// Its zero value is ready for use; neither the transcript nor the feed is modified.
type ToolDetailCache struct {
	mu     sync.Mutex
	items  map[toolDetailKey]*list.Element
	recent list.List
	bytes  int
}

func (c *ToolDetailCache) put(scope BrowseScope, data []byte) string {
	digest := sha256.Sum256(data)
	ref := base64.RawURLEncoding.EncodeToString(digest[:])
	key := toolDetailKey{scope, ref}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[toolDetailKey]*list.Element)
	}
	if item := c.items[key]; item != nil {
		c.recent.MoveToFront(item)
		return ref
	}
	for c.bytes+len(data) > toolDetailCacheBytes || len(c.items) >= toolDetailCacheCount {
		oldest := c.recent.Back()
		record := oldest.Value.(toolDetailRecord)
		delete(c.items, record.key)
		c.bytes -= len(record.data)
		c.recent.Remove(oldest)
	}
	c.items[key] = c.recent.PushFront(toolDetailRecord{key, data})
	c.bytes += len(data)
	return ref
}

// Get returns an immutable JSON snapshot, scoped to the exact conversation.
func (c *ToolDetailCache) Get(scope BrowseScope, ref string) (json.RawMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item := c.items[toolDetailKey{scope, ref}]
	if item == nil {
		return nil, false
	}
	c.recent.MoveToFront(item)
	return item.Value.(toolDetailRecord).data, true
}

// Summarize is a reply-only projection. Small payloads stay inline to avoid an
// additional round trip. Interactive questions always retain their full data.
func (c *ToolDetailCache) Summarize(scope BrowseScope, entries []Entry) []Entry {
	result := entries
	copied := false
	for i, entry := range entries {
		tools := entry.Tools
		changed := false
		for j, tool := range entry.Tools {
			if tool.Name == "AskUserQuestion" || tool.DetailRef != "" || len(tool.Input)+len(tool.Output) < toolDetailMinBytes && tool.Diff == nil {
				continue
			}
			data, err := json.Marshal(tool)
			if err != nil || len(data) > toolDetailCacheBytes {
				continue
			}
			summary := tool
			summary.Input, summary.Output, summary.Diff = "", "", nil
			if summary.State == "" {
				if tool.Error {
					summary.State = "failed"
				} else if tool.Output != "" {
					summary.State = "completed"
				}
			}
			summary.Summary = toolSummary(tool)
			// Reserve the exact size of a SHA-256 base64url reference before comparing.
			summary.DetailRef = strings.Repeat("x", 43)
			projected, err := json.Marshal(summary)
			if err != nil || len(projected) >= len(data) {
				continue
			}
			summary.DetailRef = c.put(scope, data)
			if !changed {
				tools = append([]ToolActivity(nil), entry.Tools...)
				changed = true
			}
			tools[j] = summary
		}
		if changed {
			if !copied {
				result = append([]Entry(nil), entries...)
				copied = true
			}
			result[i].Tools = tools
		}
	}
	return result
}

func toolSummary(tool ToolActivity) string {
	var input struct {
		Path    string `json:"path"`
		Command string `json:"command"`
	}
	if json.Unmarshal([]byte(tool.Input), &input) != nil {
		return ""
	}
	var value string
	switch tool.Name {
	case "read", "edit", "write", "ls", "find", "grep":
		value = input.Path
	case "bash":
		value = input.Command
	}
	value = strings.TrimSpace(value)
	value, _, _ = strings.Cut(value, "\n")
	for i := range value {
		if i >= 120 {
			return value[:i] + "…"
		}
	}
	return value
}
