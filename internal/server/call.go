package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/cost"
	"github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/wire"
)

// Router is what the model endpoints need from routing; *route.Router in
// production, a fake in tests.
type Router interface {
	Stream(ctx context.Context, call route.Call) (route.Served, <-chan provider.StreamPart, error)
	Generate(ctx context.Context, call route.Call) (route.Served, *provider.GenerateResult, error)
	Menu(call route.Call) ([]route.Listing, error)
}

// maxBodyBytes fits a prompt carrying base64 images and PDFs.
const maxBodyBytes = 64 << 20

// decodeCall reads the native wire request and helm's headers. A failure
// has already been answered when ok is false.
func decodeCall(w http.ResponseWriter, r *http.Request) (call route.Call, ok bool) {
	call = callFromHeaders(r)
	req, err := wire.Decode(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err == nil {
		call.Options, err = req.CallOptions()
	}
	if refuseBody(w, r, err) {
		return call, false
	}
	call.Model = req.Model
	call.PolicyBody = req.Policy
	call.Narrow = req.Route
	call.Surface = "native"
	return call, true
}

// refuseBody answers a request whose body couldn't be read; false when
// there's nothing to refuse.
func refuseBody(w http.ResponseWriter, r *http.Request, err error) bool {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, r, http.StatusRequestEntityTooLarge, "too_large", "request body is over 64 MiB")
	case err != nil:
		writeError(w, r, http.StatusBadRequest, string(route.ClassInvalidRequest), err.Error())
	default:
		return false
	}
	return true
}

// callFromHeaders reads who is calling and helm's x-helm-* headers.
func callFromHeaders(r *http.Request) route.Call {
	info := infoFrom(r.Context())
	return route.Call{
		Caller:       info.caller,
		RequestID:    info.id,
		Tenant:       r.Header.Get("x-helm-tenant"),
		Conversation: r.Header.Get("x-helm-conversation"),
		PolicyName:   r.Header.Get("x-helm-policy"),
		PolicyHash:   r.Header.Get("x-helm-policy-hash"),
	}
}

// statusFor maps a call's error class to its HTTP status (api.md#errors).
var statusFor = map[route.Class]int{
	route.ClassInvalidRequest:   http.StatusBadRequest,
	route.ClassInvalidPolicy:    http.StatusBadRequest,
	route.ClassUnknownPolicy:    http.StatusBadRequest,
	route.ClassCapability:       http.StatusBadRequest, // the policy didn't retry it elsewhere
	route.ClassContextLength:    http.StatusBadRequest,
	route.ClassPolicyForbidden:  http.StatusForbidden,
	route.ClassInlineForbidden:  http.StatusForbidden,
	route.ClassTenantForbidden:  http.StatusForbidden,
	route.ClassUnknownModel:     http.StatusNotFound,
	route.ClassModelNotInPolicy: http.StatusNotFound,
	route.ClassPolicyHash:       http.StatusConflict,
	route.ClassNoEndpoint:       http.StatusServiceUnavailable,
	route.ClassTimeout:          http.StatusGatewayTimeout,
	route.ClassCancelled:        499, // the caller left; nobody reads this
}

// writeCallError answers a call that failed before any output.
func writeCallError(w http.ResponseWriter, r *http.Request, err error) {
	e := route.Classify(err)
	status, ok := statusFor[e.Class]
	if !ok {
		status = http.StatusBadGateway
	}
	writeJSON(w, status, errorBody{Error: errorDetail{
		Class:     string(e.Class),
		Message:   e.Message,
		Attempts:  wireAttempts(e.Attempts),
		RequestID: infoFrom(r.Context()).id,
	}})
}

func wireAttempts(attempts []route.Attempt) []wire.Attempt {
	out := make([]wire.Attempt, 0, len(attempts))
	for _, a := range attempts {
		out = append(out, wire.Attempt{Endpoint: a.Endpoint, Class: string(a.Class), Message: a.Message, Ms: a.Took.Milliseconds()})
	}
	return out
}

// setServedHeaders names what served the call. For a stream they go out
// when it commits; the summary repeats them.
func setServedHeaders(w http.ResponseWriter, served route.Served) {
	h := w.Header()
	h.Set("x-helm-model", string(served.Model))
	h.Set("x-helm-endpoint", served.Endpoint.ID())
	h.Set("x-helm-attempts", strconv.Itoa(len(served.Attempts)+1))
}

// summary is the `helm` object for a call that reached an endpoint.
func summary(served route.Served, status string, usage provider.Usage, start, firstToken time.Time) wire.Summary {
	tokens := cost.FromUsage(usage)
	s := wire.Summary{
		Status:               status,
		Model:                string(served.Model),
		Endpoint:             served.Endpoint.ID(),
		Attempts:             wireAttempts(served.Attempts),
		Usage:                tokens,
		UpstreamCostMicroUSD: int64(served.Cost(tokens)),
		DurationMs:           time.Since(start).Milliseconds(),
	}
	if !firstToken.IsZero() {
		s.TTFTMs = firstToken.Sub(start).Milliseconds()
	}
	return s
}
