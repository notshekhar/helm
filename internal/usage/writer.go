package usage

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Store takes a batch of events. It must be idempotent on Event.ID: a
// replayed batch may hold events already stored.
type Store interface {
	InsertUsage(ctx context.Context, events []Event) error
}

// The writer's numbers (usage.md#writer).
const (
	bufferSize = 10_000
	batchSize  = 500
)

// Timings; vars so tests run in milliseconds.
var (
	flushEvery  = time.Second
	replayEvery = time.Minute
	insertLimit = 10 * time.Second // one insert; a slow Postgres spills instead of stalling
)

// Writer moves events to the store in the background. Emit never blocks.
type Writer struct {
	store  Store
	spill  *spill // nil: no data dir, nowhere to spill
	logger *slog.Logger
	now    func() time.Time

	in      chan Event
	closing chan struct{}
	done    chan struct{}
	once    sync.Once
	closed  atomic.Bool
	dropped atomic.Int64
}

// NewWriter starts a writer. spillDir "" means events that can't be stored
// are dropped — loudly.
func NewWriter(store Store, spillDir string, logger *slog.Logger) *Writer {
	w := &Writer{store: store, logger: logger, now: time.Now,
		in: make(chan Event, bufferSize), closing: make(chan struct{}), done: make(chan struct{})}
	if spillDir != "" {
		w.spill = &spill{dir: spillDir}
	}
	go w.run()
	return w
}

// Emit queues one event. A full queue (Postgres down and the disk full)
// drops it at error level: a lost cost record must be loud.
func (w *Writer) Emit(e Event) {
	if w.closed.Load() {
		w.drop(e, "the writer is closed")
		return
	}
	select {
	case w.in <- e:
	default:
		w.drop(e, "the queue is full")
	}
}

// Dropped counts events lost for good.
func (w *Writer) Dropped() int64 { return w.dropped.Load() }

// Close stores (or spills) everything queued, then returns.
func (w *Writer) Close() {
	w.once.Do(func() {
		w.closed.Store(true)
		close(w.closing)
	})
	<-w.done
}

func (w *Writer) run() {
	defer close(w.done)
	w.replay()
	flush := time.NewTicker(flushEvery)
	defer flush.Stop()
	replay := time.NewTicker(replayEvery)
	defer replay.Stop()
	var batch []Event
	for {
		select {
		case e := <-w.in:
			if batch = append(batch, e); len(batch) >= batchSize {
				batch = w.write(batch)
			}
		case <-flush.C:
			batch = w.write(batch)
		case <-replay.C:
			w.replay()
		case <-w.closing:
			w.write(w.drain(batch))
			return
		}
	}
}

// drain takes whatever is still queued once Close has been called.
func (w *Writer) drain(batch []Event) []Event {
	for {
		select {
		case e := <-w.in:
			batch = append(batch, e)
		default:
			return batch
		}
	}
}

// write stores a batch, or spills it, and returns the empty batch to reuse.
func (w *Writer) write(batch []Event) []Event {
	if len(batch) == 0 {
		return batch
	}
	if err := w.insert(batch); err != nil {
		w.logger.Warn("usage store unavailable; spilling to disk", "events", len(batch), "err", err)
		w.spillOrDrop(batch)
	}
	return batch[:0]
}

func (w *Writer) insert(batch []Event) error {
	ctx, cancel := context.WithTimeout(context.Background(), insertLimit)
	defer cancel()
	return w.store.InsertUsage(ctx, batch)
}

func (w *Writer) spillOrDrop(batch []Event) {
	if w.spill == nil {
		for _, e := range batch {
			w.drop(e, "no data dir to spill to")
		}
		return
	}
	if err := w.spill.append(batch, w.now()); err != nil {
		for _, e := range batch {
			w.drop(e, "spill failed: "+err.Error())
		}
	}
}

func (w *Writer) replay() {
	if w.spill == nil {
		return
	}
	n, err := w.spill.replay(w.insert, batchSize)
	if n > 0 {
		w.logger.Info("replayed spilled usage", "events", n)
	}
	if err != nil {
		w.logger.Warn("usage replay stopped; will retry", "err", err)
	}
}

func (w *Writer) drop(e Event, why string) {
	w.dropped.Add(1)
	w.logger.Error("usage event dropped", "why", why, "id", e.ID, "request_id", e.RequestID,
		"tenant", e.Tenant, "endpoint", e.Endpoint, "cost_micro_usd", e.CostMicroUSD)
}
