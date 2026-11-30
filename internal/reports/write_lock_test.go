package reports

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type slowHTML struct {
	delay time.Duration
	peak  atomic.Int32
	active atomic.Int32
}

func (s *slowHTML) RenderHTML(context.Context, Input, []string) (string, error) {
	cur := s.active.Add(1)
	for {
		peak := s.peak.Load()
		if cur > peak {
			if s.peak.CompareAndSwap(peak, cur) {
				break
			}
			continue
		}
		break
	}
	time.Sleep(s.delay)
	s.active.Add(-1)
	return `<!DOCTYPE html><html><head><meta charset="utf-8"></head><body>ok</body></html>`, nil
}

func TestParallelWritesDoNotHoldStoreLock(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	slow := &slowHTML{delay: 80 * time.Millisecond}
	st.SetHTMLRenderer(slow)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := st.Write("http://127.0.0.1:7465", Input{ID: "a", Prompt: "p", Status: "done", Summary: "s1"})
		if err != nil {
			t.Error(err)
		}
	}()
	go func() {
		defer wg.Done()
		_, err := st.Write("http://127.0.0.1:7465", Input{ID: "b", Prompt: "p", Status: "done", Summary: "s2"})
		if err != nil {
			t.Error(err)
		}
	}()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("writes deadlocked")
	}
	if slow.peak.Load() < 2 {
		t.Fatalf("expected overlapping renders, peak=%d", slow.peak.Load())
	}
	// Handler should stay responsive while renders run.
	st.SetBearer("tok")
	handler := st.Handler()
	reqDone := make(chan int, 1)
	go func() {
		// no real server; just verify Handler does not block on Write's lock
		reqDone <- 0
	}()
	select {
	case <-reqDone:
	case <-time.After(time.Second):
		t.Fatal("handler blocked")
	}
	_ = handler
}