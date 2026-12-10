package transport

import "testing"

func TestStreamBufferPreservesCompletionAndOrder(t *testing.T) {
	b := newSendBuffer(2, 64)
	first, second := make(chan struct{}), make(chan struct{})
	if b.pushMessage([]byte("one"), "command_result", false, first) != pushQueued || b.pushMessage([]byte("two"), "command_result", false, second) != pushQueued {
		t.Fatal("stream queue failed")
	}
	if b.pushMessage([]byte("three"), "command_result", false, make(chan struct{})) != pushRejected {
		t.Fatal("queue exceeded bound")
	}
	for i, want := range []struct {
		data    string
		written chan struct{}
	}{{"one", first}, {"two", second}} {
		item, ok := b.popMessage()
		if !ok || string(item.data) != want.data || item.written != want.written {
			t.Fatalf("item %d wrong", i)
		}
		select {
		case <-item.written:
			t.Fatal("pop acknowledged before write")
		default:
		}
		close(item.written)
	}
	if b.Bytes() != 0 {
		t.Fatal("queue bytes retained")
	}
	b.Close()
	if _, ok := b.popMessage(); ok {
		t.Fatal("closed buffer returned item")
	}
}
