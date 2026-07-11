package broadcast

import (
	"testing"
	"time"
)

func TestPublishNeverBlocksOnASlowSubscriber(t *testing.T) {
	h := New()
	_, cancel := h.Subscribe() // 一度も受信しない購読者
	defer cancel()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			h.Publish([]byte("x"))
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a subscriber that never reads; one dead tab would stall event ingestion")
	}
}

func TestSubscriberGetsTheLatestNotTheOldest(t *testing.T) {
	h := New()
	ch, cancel := h.Subscribe()
	defer cancel()

	for i := 0; i < 50; i++ {
		h.Publish([]byte{byte(i)})
	}
	// バッファが溢れたら、古いものではなく最新が残っていること。
	last := <-timeoutRecv(t, ch)
	if last[0] != 49 {
		t.Fatalf("subscriber saw stale state %d; a coalescing buffer must keep the newest", last[0])
	}
}

func timeoutRecv(t *testing.T, ch <-chan []byte) chan []byte {
	t.Helper()
	out := make(chan []byte, 1)
	go func() {
		select {
		case v := <-ch:
			out <- v
		case <-time.After(time.Second):
			t.Error("no message arrived")
			out <- []byte{0}
		}
	}()
	return out
}

func TestCancelRemovesTheSubscriber(t *testing.T) {
	h := New()
	_, cancel := h.Subscribe()
	if h.Len() != 1 {
		t.Fatalf("Len = %d, want 1", h.Len())
	}
	cancel()
	if h.Len() != 0 {
		t.Fatalf("Len = %d after cancel, want 0", h.Len())
	}
	cancel() // 二重解除で panic しないこと
}
