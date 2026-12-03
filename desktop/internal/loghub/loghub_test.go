package loghub

import (
	"fmt"
	"sync"
	"testing"
)

func TestHub_RingBufferBoundAndConcurrency(t *testing.T) {
	t.Parallel()

	hub := New(10)
	var mu sync.Mutex
	emitted := 0
	hub.SetListener(func(Entry) {
		mu.Lock()
		emitted++
		mu.Unlock()
	})

	var wg sync.WaitGroup
	for i := range 25 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			hub.Add("info", "test", fmt.Sprintf("message-%d", idx))
		}(i)
	}
	wg.Wait()

	entries := hub.List()
	if len(entries) != 10 {
		t.Fatalf("len(entries) = %d, want 10 (ring buffer cap)", len(entries))
	}
	mu.Lock()
	gotEmitted := emitted
	mu.Unlock()
	if gotEmitted != 25 {
		t.Fatalf("emitted = %d, want 25", gotEmitted)
	}

	hub.Clear()
	if got := len(hub.List()); got != 0 {
		t.Fatalf("after Clear len = %d, want 0", got)
	}
}
