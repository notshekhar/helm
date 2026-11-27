package server

import (
	"net/http"
	"time"

	"github.com/notshekhar/helm/internal/wire"
)

// generate serves POST /v1/generate: the same request as /v1/stream,
// answered with one JSON object.
func (s *Server) generate(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	call, ok := decodeCall(w, r)
	if !ok {
		return
	}
	served, res, err := s.deps.Router.Generate(r.Context(), call)
	if err != nil {
		writeCallError(w, r, err)
		return
	}
	content := make([]wire.OutPart, 0, len(res.Content))
	for _, c := range res.Content {
		content = append(content, wire.EncodeContent(c))
	}
	setServedHeaders(w, served)
	writeJSON(w, http.StatusOK, wire.GenerateResponse{
		Content:          content,
		FinishReason:     wire.EncodeFinishReason(res.FinishReason),
		Usage:            wire.EncodeUsage(res.Usage),
		ProviderMetadata: res.ProviderMetadata,
		Warnings:         res.Warnings,
		Helm:             summary(served, "ok", res.Usage, start, time.Time{}),
	})
}
