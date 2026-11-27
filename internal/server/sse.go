package server

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
)

// sse writes a text/event-stream, flushing every event so the caller sees
// each token as it arrives.
type sse struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// startSSE commits the response: status and headers can't change after.
func startSSE(w http.ResponseWriter) *sse {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx would otherwise hold tokens back
	w.WriteHeader(http.StatusOK)
	s := &sse{w: w, rc: http.NewResponseController(w)}
	s.rc.Flush()
	return s
}

// event writes one named event (the native wire). Errors mean the caller
// has gone; the stream's context is cancelled then too, so they're not
// reported here.
func (s *sse) event(name string, data any) {
	payload, ok := encode(data)
	if !ok {
		name = "error"
	}
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, payload)
	s.rc.Flush()
}

// data writes one unnamed event, as OpenAI streams do.
func (s *sse) data(data any) {
	payload, _ := encode(data)
	fmt.Fprintf(s.w, "data: %s\n\n", payload)
	s.rc.Flush()
}

// done ends an OpenAI stream.
func (s *sse) done() {
	fmt.Fprint(s.w, "data: [DONE]\n\n")
	s.rc.Flush()
}

// encode marshals with stable map order, so the same part is always the
// same bytes. A value that can't be encoded becomes an error payload.
func encode(data any) (payload []byte, ok bool) {
	payload, err := json.Marshal(data, json.Deterministic(true))
	if err != nil {
		payload, _ = json.Marshal(map[string]string{"class": "server", "message": "unencodable part: " + err.Error()})
		return payload, false
	}
	return payload, true
}

// ping keeps proxies from cutting a stream while a slow model thinks.
func (s *sse) ping() {
	fmt.Fprint(s.w, ": ping\n\n")
	s.rc.Flush()
}
