package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/notshekhar/helm/internal/route"
)

// errShutdown ends the streams still open when the drain runs out. Each
// sends it as its last error, so the product can tell the user rather
// than see the connection drop.
var errShutdown = &route.Error{Class: route.ClassShutdown, Message: "helm is shutting down; send the request again"}

// cutoffGrace is how long streams get to write that error once cut, before
// their connections are closed under them.
const cutoffGrace = 2 * time.Second

// cutoff tracks the open streams so the drain can end them all at once.
type cutoff struct {
	ctx  context.Context
	cut  context.CancelCauseFunc
	open sync.WaitGroup
}

func newCutoff() *cutoff {
	ctx, cut := context.WithCancelCause(context.Background())
	return &cutoff{ctx: ctx, cut: cut}
}

// join returns a context for one stream: ctx, also ended by the cutoff.
// Call done when the stream has written its last event.
func (c *cutoff) join(ctx context.Context) (streamCtx context.Context, done func()) {
	c.open.Add(1)
	streamCtx, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(c.ctx, func() { cancel(errShutdown) })
	return streamCtx, func() {
		stop()
		cancel(nil)
		c.open.Done()
	}
}

// now ends every open stream and waits up to grace for them to finish.
func (c *cutoff) now(grace time.Duration) {
	c.cut(errShutdown)
	finished := make(chan struct{})
	go func() { c.open.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(grace):
	}
}

// wasCut reports whether ctx ended because of the cutoff.
func wasCut(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errShutdown)
}
