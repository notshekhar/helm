package server

import (
	"encoding/json/v2"
	"net/http"

	"github.com/notshekhar/helm/internal/wire"
)

// errorBody is helm's one error shape (see docs/helm/api.md#errors).
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Class     string         `json:"class"`
	Message   string         `json:"message"`
	Attempts  []wire.Attempt `json:"attempts,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.MarshalWrite(w, body, json.Deterministic(true)) // the client may be gone; nothing useful to do on error
}

func writeError(w http.ResponseWriter, r *http.Request, status int, class, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{
		Class:     class,
		Message:   message,
		RequestID: infoFrom(r.Context()).id,
	}})
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusNotFound, "not_found", "no such endpoint")
}

// statusRecorder remembers the status code for the access log. Unwrap lets
// http.ResponseController reach the real writer (to flush streams later).
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
