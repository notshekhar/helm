package server

import (
	"context"
	"net/http"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/wire"
)

// pingEvery is how often a stream with no token yet gets a keep-alive.
var pingEvery = 15 * time.Second

// stream serves POST /v1/stream: native wire request in, SSE out, always
// ending with the `helm` summary event.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	call, ok := decodeCall(w, r)
	if !ok {
		return
	}
	ctx, done := s.cutoff.join(r.Context())
	defer done()
	served, parts, err := s.deps.Router.Stream(ctx, call)
	if err != nil {
		writeCallError(w, r, err)
		return
	}
	setServedHeaders(w, served)
	out := startSSE(w)
	relayed := relay(ctx, parts, out, func(part provider.StreamPart) { sendNative(out, part) })
	out.event("helm", summary(served, relayed.status, relayed.usage, start, relayed.firstToken))
}

// relayed is what the summary needs from a finished relay.
type relayed struct {
	status     string // ok | error | cancelled | shutdown
	usage      provider.Usage
	firstToken time.Time
}

// relay hands each part to emit until the upstream closes the stream,
// pinging out while no token has come. It always drains the channel, even
// after the caller leaves: pigo's reader goroutine exits only once its
// parts are taken or ctx ends. Once the cutoff ends ctx, the parts still
// coming (the upstream's own "cancelled") are dropped for the shutdown
// error.
func relay(ctx context.Context, parts <-chan provider.StreamPart, out *sse, emit func(provider.StreamPart)) relayed {
	result := relayed{status: "ok"}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ping.C:
			if result.firstToken.IsZero() {
				out.ping()
			}
		case part, open := <-parts:
			if !open {
				return result.end(ctx, emit)
			}
			if wasCut(ctx) {
				continue
			}
			result.note(part)
			emit(part)
		}
	}
}

// end settles the status once the parts stop, sending the shutdown error
// when the cutoff ended the stream.
func (r relayed) end(ctx context.Context, emit func(provider.StreamPart)) relayed {
	switch {
	case wasCut(ctx):
		r.status = "shutdown"
		emit(provider.ErrorPart{Err: errShutdown})
	case ctx.Err() != nil:
		r.status = "cancelled"
	}
	return r
}

// note records what the summary needs from one part.
func (r *relayed) note(part provider.StreamPart) {
	switch p := part.(type) {
	case provider.TextDelta, provider.ReasoningDelta, provider.ToolInputDelta, provider.ToolCall:
		if r.firstToken.IsZero() {
			r.firstToken = time.Now()
		}
	case provider.Finish:
		r.usage = p.Usage
	case provider.ErrorPart:
		r.status = "error"
	}
}

// sendNative writes one part as a native wire event.
func sendNative(out *sse, part provider.StreamPart) {
	if p, isErr := part.(provider.ErrorPart); isErr {
		out.event("error", streamError(p))
		return
	}
	if encoded, ok := wire.EncodePart(part); ok {
		out.event(encoded.Type, encoded)
	}
}

// streamError is an error after the stream committed, as either surface
// reports it.
func streamError(p provider.ErrorPart) wire.StreamError {
	e := route.Classify(p.Err)
	return wire.StreamError{Class: string(e.Class), Message: e.Message, Retryable: e.Class.Retryable()}
}
