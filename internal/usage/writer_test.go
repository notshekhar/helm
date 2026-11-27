package usage

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func init() {
	flushEvery = 5 * time.Millisecond
	replayEvery = 20 * time.Millisecond
}

// fakeStore is Postgres that can be "stopped". Like the real one it keeps
// one row per id, however often an id arrives.
type fakeStore struct {
	mu      sync.Mutex
	down    bool
	rows    map[string]Event
	inserts int // id arrivals, duplicates included
}

func newStore() *fakeStore { return &fakeStore{rows: map[string]Event{}} }

func (s *fakeStore) InsertUsage(_ context.Context, events []Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		return errors.New("connection refused")
	}
	for _, e := range events {
		s.rows[e.ID] = e
		s.inserts++
	}
	return nil
}

func (s *fakeStore) setDown(down bool) { s.mu.Lock(); s.down = down; s.mu.Unlock() }
func (s *fakeStore) count() int        { s.mu.Lock(); defer s.mu.Unlock(); return len(s.rows) }

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func events(n int, prefix string) []Event {
	out := make([]Event, n)
	for i := range out {
		out[i] = Event{ID: NewID(time.Now()), RequestID: prefix, CreatedAt: time.Now()}
	}
	return out
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// The H5 test: Postgres stops mid-run, events spill, Postgres comes back,
// and every event ends up stored exactly once.
func TestPostgresStoppedMidRun(t *testing.T) {
	store := newStore()
	dir := t.TempDir()
	w := NewWriter(store, dir, quiet())

	before, during, after := events(700, "before"), events(1200, "during"), events(300, "after")
	for _, e := range before {
		w.Emit(e)
	}
	waitFor(t, "the first events to be stored", func() bool { return store.count() == 700 })

	store.setDown(true)
	for _, e := range during {
		w.Emit(e)
	}
	waitFor(t, "a spill file", func() bool { files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl")); return len(files) > 0 })

	store.setDown(false)
	for _, e := range after {
		w.Emit(e)
	}
	waitFor(t, "every event to be stored", func() bool { return store.count() == 2200 })
	w.Close()

	for _, e := range append(append(before, during...), after...) {
		if _, ok := store.rows[e.ID]; !ok {
			t.Fatalf("event %s (%s) was lost", e.ID, e.RequestID)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl")); len(files) != 0 {
		t.Errorf("replayed spill files must be removed: %v", files)
	}
	if w.Dropped() != 0 {
		t.Errorf("%d dropped", w.Dropped())
	}
}

func TestCloseFlushes(t *testing.T) {
	store := newStore()
	w := NewWriter(store, t.TempDir(), quiet())
	for _, e := range events(42, "x") {
		w.Emit(e)
	}
	w.Close()
	if store.count() != 42 {
		t.Errorf("Close must store what's queued: %d of 42", store.count())
	}
}

func TestSpillSurvivesARestart(t *testing.T) {
	store := newStore()
	store.setDown(true)
	dir := t.TempDir()
	w := NewWriter(store, dir, quiet())
	for _, e := range events(10, "x") {
		w.Emit(e)
	}
	w.Close() // Postgres still down: it all goes to disk

	store.setDown(false)
	w = NewWriter(store, dir, quiet()) // the next boot replays first
	defer w.Close()
	waitFor(t, "the replay", func() bool { return store.count() == 10 })
}

// A crash mid-write leaves a torn last line; the rest still replays.
func TestTornSpillLine(t *testing.T) {
	dir := t.TempDir()
	s := spill{dir: dir}
	if err := s.append(events(3, "x"), time.Now()); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	f, _ := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"id":"half`)
	f.Close()

	var got []Event
	n, err := s.replay(func(b []Event) error { got = append(got, b...); return nil }, 2)
	if err != nil || n != 3 || len(got) != 3 {
		t.Fatalf("got %d events, %v", n, err)
	}
}

func TestNowhereToSpillIsLoud(t *testing.T) {
	store := newStore()
	store.setDown(true)
	var logs strings.Builder
	w := NewWriter(store, "", slog.New(slog.NewTextHandler(&logs, nil)))
	w.Emit(Event{ID: "e1", CostMicroUSD: 999})
	w.Close()
	if w.Dropped() != 1 || !strings.Contains(logs.String(), "usage event dropped") || !strings.Contains(logs.String(), "cost_micro_usd=999") {
		t.Errorf("dropped %d, logs: %s", w.Dropped(), logs.String())
	}
}

func TestEmitAfterCloseDrops(t *testing.T) {
	w := NewWriter(newStore(), "", quiet())
	w.Close()
	w.Emit(Event{ID: "late"})
	if w.Dropped() != 1 {
		t.Error("an event after Close is dropped, and counted")
	}
}

func TestNewID(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	a, b := NewID(now), NewID(now.Add(time.Millisecond))
	if len(a) != 36 || a[14] != '7' || !strings.ContainsAny(string(a[19]), "89ab") {
		t.Errorf("not a v7 uuid: %s", a)
	}
	if a >= b {
		t.Errorf("ids must sort by time: %s vs %s", a, b)
	}
}
