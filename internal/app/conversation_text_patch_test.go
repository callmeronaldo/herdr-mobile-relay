package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConversationTextAppend(t *testing.T) {
	base := strings.Repeat("中文🙂", 80)
	for _, c := range []struct {
		name, id, previous, current string
		want                        bool
	}{
		{"append Unicode", "live:1", base, base + "\n下一段🙂", true},
		{"rewrite", "live:1", base, "new " + base, false},
		{"shrink", "live:1", base, base[:30], false},
		{"unchanged", "live:1", base, base, false},
		{"committed", "pi:1", base, base + "x", false},
		{"short", "live:1", "short", "shorter", false},
		{"over limit", "live:1", base, base + strings.Repeat("x", 65536), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			patch, ok := appendConversationText(c.id, c.previous, c.current)
			if ok != c.want {
				t.Fatalf("got %v want %v", ok, c.want)
			}
			if ok && (patch.BaseBytes != len(c.previous) || c.previous+patch.Append != c.current || patch.ID != c.id) {
				t.Fatalf("incorrect patch: %+v", patch)
			}
		})
	}
}

func TestConversationTextAppendWireSize(t *testing.T) {
	base := strings.Repeat("abc中文", 1000)
	patch, ok := appendConversationText("live:1", base, base+"more")
	if !ok {
		t.Fatal("expected patch")
	}
	wire, _ := json.Marshal(patch)
	if len(wire) >= len(base)/10 {
		t.Fatalf("patch unexpectedly large: %d", len(wire))
	}
}
