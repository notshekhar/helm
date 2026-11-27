package server

import (
	"net/http"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/wire/openai"
)

// chatCompletions serves POST /v1/chat/completions: OpenAI's format in and
// out, over the same router as the native wire.
func (s *Server) chatCompletions(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	call, req, ok := decodeOpenAICall(w, r)
	if !ok {
		return
	}
	id := "chatcmpl-" + call.RequestID
	if req.Stream {
		s.completionStream(w, r, call, id, start)
		return
	}
	served, res, err := s.deps.Router.Generate(r.Context(), call)
	if err != nil {
		writeCallError(w, r, err)
		return
	}
	setServedHeaders(w, served)
	sum := summary(served, "ok", res.Usage, start, time.Time{})
	writeJSON(w, http.StatusOK, openai.CompletionOf(id, start.Unix(), string(served.Model), res, sum))
}

func (s *Server) completionStream(w http.ResponseWriter, r *http.Request, call route.Call, id string, start time.Time) {
	ctx, done := s.cutoff.join(r.Context())
	defer done()
	served, parts, err := s.deps.Router.Stream(ctx, call)
	if err != nil {
		writeCallError(w, r, err)
		return
	}
	setServedHeaders(w, served)
	out := startSSE(w)
	chunks := openai.NewChunker(id, start.Unix(), string(served.Model))
	out.data(chunks.Start())
	relayed := relay(ctx, parts, out, func(part provider.StreamPart) {
		if p, isErr := part.(provider.ErrorPart); isErr {
			out.data(map[string]any{"error": streamError(p)})
			return
		}
		if chunk, ok := chunks.Part(part); ok {
			out.data(chunk)
		}
	})
	out.data(chunks.End(summary(served, relayed.status, relayed.usage, start, relayed.firstToken)))
	out.done()
}

// decodeOpenAICall reads a chat completions request and helm's headers. A
// failure has already been answered when ok is false.
func decodeOpenAICall(w http.ResponseWriter, r *http.Request) (call route.Call, req openai.Request, ok bool) {
	call = callFromHeaders(r)
	req, err := openai.Decode(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err == nil {
		call.Options, err = req.CallOptions()
	}
	if refuseBody(w, r, err) {
		return call, req, false
	}
	call.Model = req.Model
	call.PolicyBody = req.Policy
	call.Narrow = req.Narrowing()
	call.Surface = "openai"
	return call, req, true
}
