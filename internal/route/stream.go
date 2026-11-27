package route

import (
	"context"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
)

// committed is a stream that has produced content: from here on it's this
// endpoint's, failures included (routing.md#first-token-commit).
type committed struct {
	early  []provider.StreamPart // what arrived up to and including the first content
	rest   <-chan provider.StreamPart
	cancel context.CancelFunc // ends this attempt's upstream call
}

// firstContent starts the stream and waits for its first content. An error
// or a timeout before it is the attempt failing, so the next endpoint can
// still be tried; the caller has seen nothing.
func firstContent(ctx context.Context, m provider.LanguageModel, opts provider.CallOptions, wait time.Duration) (*committed, error) {
	ctx, cancel := context.WithCancel(ctx)
	res, err := m.DoStream(ctx, opts)
	if err != nil {
		cancel()
		return nil, err
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var early []provider.StreamPart
	for {
		select {
		case <-timer.C:
			abandon(cancel, res.Stream)
			return nil, errTimedOut("no first token", wait)
		case part, open := <-res.Stream:
			if !open {
				if err := ctx.Err(); err != nil { // the caller left, or the total timeout hit
					cancel()
					return nil, err
				}
				// An empty answer: commit what came.
				return &committed{early: early, rest: closedParts(), cancel: cancel}, nil
			}
			if e, isErr := part.(provider.ErrorPart); isErr {
				abandon(cancel, res.Stream)
				return nil, e.Err
			}
			early = append(early, part)
			if commits(part) {
				return &committed{early: early, rest: res.Stream, cancel: cancel}, nil
			}
		}
	}
}

// commits reports whether a part is content the caller must see.
// stream-start, metadata and block openings don't commit.
func commits(part provider.StreamPart) bool {
	switch part.(type) {
	case provider.TextDelta, provider.ReasoningDelta, provider.ToolInputDelta, provider.ToolCall,
		provider.File, provider.Source, provider.ToolResult, provider.Finish:
		return true
	}
	return false
}

// forward copies a committed stream to the caller. A gap longer than the
// idle timeout ends it with a timeout error; any error after commit counts
// against the endpoint's health. When it's over, the upstream hold is
// settled and the serving attempt's usage recorded, partial or not.
func (r *Router) forward(ctx context.Context, c *committed, p *prepared, served Served, done context.CancelFunc) <-chan provider.StreamPart {
	out := make(chan provider.StreamPart)
	go func() {
		defer close(out)
		used, failure := r.relayCommitted(ctx, c, served.Endpoint.ID(), p.settings.Idle, out)
		c.cancel()
		done()
		served.release(usedTokens(used))
		r.emitServed(p, served, used, failure)
	}()
	return out
}

// relayCommitted sends every part on and returns the usage reported and
// how the stream failed, if it did.
func (r *Router) relayCommitted(ctx context.Context, c *committed, endpoint string, idle time.Duration, out chan<- provider.StreamPart) (used provider.Usage, failure *Error) {
	note := func(part provider.StreamPart) {
		switch p := part.(type) {
		case provider.Finish:
			used = p.Usage
		case provider.ErrorPart:
			failure = Classify(p.Err)
			if failure.Class != ClassCancelled {
				r.health.Failed(endpoint)
			}
		}
	}
	for _, part := range c.early {
		note(part)
		out <- part
	}
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			stalled := provider.ErrorPart{Err: errTimedOut("the stream went quiet", idle)}
			note(stalled)
			out <- stalled
			abandon(c.cancel, c.rest)
			return used, failure
		case part, open := <-c.rest:
			if !open {
				if failure == nil && ctx.Err() != nil {
					failure = Classify(ctx.Err())
				}
				return used, failure
			}
			note(part)
			out <- part
			timer.Reset(idle)
		}
	}
}

// abandon ends an upstream call nobody will read, draining it so pigo's
// reader goroutine can exit.
func abandon(cancel context.CancelFunc, parts <-chan provider.StreamPart) {
	cancel()
	go func() {
		for range parts {
		}
	}()
}

func closedParts() <-chan provider.StreamPart {
	ch := make(chan provider.StreamPart)
	close(ch)
	return ch
}
