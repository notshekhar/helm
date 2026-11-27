package route

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/ai/providerutil"
	"github.com/notshekhar/helm/internal/catalog"
)

// Class names why a request or an attempt failed (docs/helm/routing.md
// #error-classes and api.md#errors). Products branch on it; the server
// maps it to a status.
type Class string

const (
	// The request's fault, found before any upstream call.
	ClassInvalidRequest   Class = "invalid_request"
	ClassUnknownModel     Class = "unknown_model"
	ClassModelNotInPolicy Class = "model_not_in_policy"
	ClassUnknownPolicy    Class = "unknown_policy"
	ClassInvalidPolicy    Class = "invalid_policy"
	ClassPolicyHash       Class = "policy_hash_unknown"
	ClassPolicyForbidden  Class = "policy_not_allowed"
	ClassInlineForbidden  Class = "inline_policy_not_allowed"
	ClassTenantForbidden  Class = "tenant_not_allowed"

	// Every endpoint failed or none could serve.
	ClassNoEndpoint Class = "no_endpoint"

	// One attempt's outcome.
	ClassRateLimit     Class = "rate_limit"
	ClassOverloaded    Class = "overloaded"
	ClassServer        Class = "server"
	ClassTimeout       Class = "timeout"
	ClassConnect       Class = "connect"
	ClassAuth          Class = "auth"
	ClassCapability    Class = "capability"
	ClassContextLength Class = "context_length"
	ClassCancelled     Class = "cancelled"
	ClassShutdown      Class = "shutdown"  // helm's drain ran out mid-request
	ClassSaturated     Class = "saturated" // skipped: the upstream is at its limit
)

// Retryable reports whether another endpoint could succeed where this one
// failed — the classes a policy's retry.on may name.
func (c Class) Retryable() bool {
	switch c {
	case ClassRateLimit, ClassOverloaded, ClassServer, ClassTimeout, ClassConnect, ClassAuth, ClassCapability, ClassContextLength:
		return true
	}
	return false
}

// Error is a classified failure. Message is safe to return to the caller:
// the upstream's own message, never prompt content.
type Error struct {
	Class    Class
	Message  string
	Attempts []Attempt // endpoints tried and failed, in order
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Class, e.Message) }

// Attempt is one endpoint that was tried and failed.
type Attempt struct {
	Endpoint string
	Class    Class
	Message  string
	Took     time.Duration
	ep       catalog.Endpoint // for its usage event
	at       time.Time
}

func fail(class Class, format string, args ...any) *Error {
	return &Error{Class: class, Message: fmt.Sprintf(format, args...)}
}

// errTimedOut wraps DeadlineExceeded so helm's own first-token and idle
// timeouts classify like the context's.
func errTimedOut(what string, after time.Duration) error {
	return fmt.Errorf("%w: %s after %s", context.DeadlineExceeded, what, after)
}

// Classify reads any error into an *Error.
func Classify(err error) *Error {
	var routed *Error
	if errors.As(err, &routed) {
		return routed
	}
	return &Error{Class: classOf(err), Message: err.Error()}
}

func classOf(err error) Class {
	switch {
	case errors.Is(err, context.Canceled):
		return ClassCancelled
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, providerutil.ErrStreamStalled):
		return ClassTimeout
	case errors.Is(err, provider.ErrInvalidPrompt), errors.Is(err, provider.ErrUnsupportedFunctionality):
		return ClassInvalidRequest
	}
	var api *provider.APICallError
	if !errors.As(err, &api) {
		return ClassServer
	}
	if class := classOfStatus(api.StatusCode); class != ClassInvalidRequest {
		return class
	}
	return classOfRefusal(api.Message + " " + api.ResponseBody)
}

// classOfStatus: a status of 0 means the call never got a response.
func classOfStatus(status int) Class {
	switch {
	case status == 0:
		return ClassConnect
	case status == http.StatusTooManyRequests:
		return ClassRateLimit
	case status == 529:
		return ClassOverloaded
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return ClassAuth
	case status == http.StatusRequestTimeout:
		return ClassTimeout
	case status >= 500:
		return ClassServer
	}
	return ClassInvalidRequest
}

// classOfRefusal tells apart the 4xx refusals another endpoint might not
// share: a context too small, or a feature this one lacks. The words come
// from the messages providers actually send.
func classOfRefusal(message string) Class {
	m := strings.ToLower(message)
	switch {
	case containsAny(m, "context length", "context_length", "maximum context", "context window", "prompt is too long", "too many tokens"):
		return ClassContextLength
	case strings.Contains(m, "not support") && containsAny(m, "tool", "function", "image", "vision", "pdf", "audio"):
		return ClassCapability
	}
	return ClassInvalidRequest
}

func containsAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}
