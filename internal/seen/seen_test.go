package seen

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu            sync.Mutex
	seen, touched []string
}

func (f *fakeStore) SeenInline(_ context.Context, hash, _, _ string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, hash)
	return nil
}

func (f *fakeStore) TouchInline(_ context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.touched = append(f.touched, hash)
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// drain writes everything queued so far.
func drain(r *Recorder) {
	for {
		select {
		case s := <-r.queue:
			r.write(context.Background(), s)
		default:
			return
		}
	}
}

func TestRepeatsAreThrottled(t *testing.T) {
	store, clk := &fakeStore{}, &clock{t: time.Unix(0, 0)}
	r := New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), clk.now)

	r.Seen("h", "oboe", "chat", []byte(`{}`))
	for range 100 {
		r.Touch("h") // within touchEvery of the first sight
	}
	clk.t = clk.t.Add(touchEvery)
	r.Touch("h")
	r.Touch("h")
	drain(r)
	if len(store.seen) != 1 || len(store.touched) != 1 {
		t.Fatalf("one sight, one touch per period: seen %v touched %v", store.seen, store.touched)
	}
}

func TestAFullQueueDropsInsteadOfBlocking(t *testing.T) {
	r := New(&fakeStore{}, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Now)
	done := make(chan struct{})
	go func() {
		for i := range queueSize + 10 {
			r.Seen(string(rune(i)), "oboe", "x", []byte(`{}`)) // nobody is running Run
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Seen blocked on a full queue")
	}
}
