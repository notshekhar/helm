package route

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/limit"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/upstream"
)

var (
	rateLimited = &provider.APICallError{Message: "slow down", StatusCode: 429}
	serverError = &provider.APICallError{Message: "boom", StatusCode: 500}
	badRequest  = &provider.APICallError{Message: "bad tool schema", StatusCode: 400}
	badKey      = &provider.APICallError{Message: "invalid api key", StatusCode: 401}
	refused     = &provider.APICallError{Cause: errors.New("connection refused")}
)

func TestPriorityOrder(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {}, "b": {}, "c": {}})
	r, _ := newTestRouter(fakes)
	served, _, err := r.Generate(context.Background(), chatCall())
	if err != nil || served.Endpoint.Upstream != "a" {
		t.Fatalf("want a, got %s %v", served.Endpoint.Upstream, err)
	}
}

func TestFailover(t *testing.T) {
	for name, err := range map[string]error{"429": rateLimited, "500": serverError, "connect": refused, "auth": badKey} {
		t.Run(name, func(t *testing.T) {
			fakes := newFakes(map[string]script{"a": {err: err}, "b": {}, "c": {}})
			r, _ := newTestRouter(fakes)
			served, _, gotErr := r.Generate(context.Background(), chatCall())
			if gotErr != nil || served.Endpoint.Upstream != "b" {
				t.Fatalf("want b after a failed, got %s %v", served.Endpoint.Upstream, gotErr)
			}
			if len(served.Attempts) != 1 || served.Attempts[0].Endpoint != "acme/chat-1@a" {
				t.Errorf("the failed attempt is reported: %+v", served.Attempts)
			}
		})
	}
}

func TestFirstTokenTimeoutFailsOver(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {parts: []provider.StreamPart{provider.StreamStart{}}, hang: true}, "b": {parts: textParts}})
	r, _ := newTestRouter(fakes)
	call := chatCall()
	call.PolicyName, call.PolicyHash, call.PolicyBody = "", inlineHash(t, fastFirstToken), []byte(fastFirstToken)

	served, parts, err := r.Stream(context.Background(), call)
	if err != nil || served.Endpoint.Upstream != "b" || served.Attempts[0].Class != ClassTimeout {
		t.Fatalf("want b after a timed out, got %+v %v", served, err)
	}
	drain(parts)
	if <-fakes.ended != "a" {
		t.Error("the timed-out call to a must be closed")
	}
}

const fastFirstToken = `{"name":"fast","models":["*"],"defaults":{"timeouts":{"firstToken":"50ms"}}}`

func inlineHash(t *testing.T, body string) string {
	t.Helper()
	h, err := policy.Hash([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestBadRequestIsNotRetried(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {err: badRequest}, "b": {}})
	r, _ := newTestRouter(fakes)
	_, _, err := r.Generate(context.Background(), chatCall())
	if Classify(err).Class != ClassInvalidRequest || fakes.count("b") != 0 {
		t.Fatalf("a bad request goes back to the caller, not to b: %v, b got %d", err, fakes.count("b"))
	}
}

func TestAllFailIsNoEndpoint(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {err: rateLimited}, "b": {err: rateLimited}, "c": {err: rateLimited}})
	r, _ := newTestRouter(fakes)
	_, _, err := r.Generate(context.Background(), chatCall())
	e := Classify(err)
	if e.Class != ClassNoEndpoint || len(e.Attempts) != 3 {
		t.Fatalf("got %+v", e)
	}
}

// After the first token the stream is the endpoint's: a failure ends it
// with an error part, and no other endpoint is asked.
func TestNoFallbackAfterFirstToken(t *testing.T) {
	broken := []provider.StreamPart{provider.TextDelta{ID: "t", Delta: "par"}, provider.ErrorPart{Err: serverError}}
	fakes := newFakes(map[string]script{"a": {parts: broken}, "b": {parts: textParts}})
	r, _ := newTestRouter(fakes)

	served, parts, err := r.Stream(context.Background(), chatCall())
	if err != nil || served.Endpoint.Upstream != "a" {
		t.Fatal(served, err)
	}
	got := drain(parts)
	if _, isErr := got[len(got)-1].(provider.ErrorPart); !isErr || got[0].(provider.TextDelta).Delta != "par" {
		t.Errorf("want the partial text then the error, got %v", got)
	}
	if fakes.count("b") != 0 {
		t.Error("b must not be tried after a committed stream fails")
	}
}

func TestErrorBeforeFirstTokenFailsOver(t *testing.T) {
	early := []provider.StreamPart{provider.StreamStart{}, provider.ErrorPart{Err: rateLimited}}
	fakes := newFakes(map[string]script{"a": {parts: early}, "b": {parts: textParts}})
	r, _ := newTestRouter(fakes)
	served, parts, err := r.Stream(context.Background(), chatCall())
	if err != nil || served.Endpoint.Upstream != "b" {
		t.Fatalf("an error before content falls through: %+v %v", served, err)
	}
	if _, isStart := drain(parts)[0].(provider.StreamStart); !isStart {
		t.Error("the caller sees b's stream from its start")
	}
}

func TestRetryAfterSkipsThenReturns(t *testing.T) {
	limited := &provider.APICallError{Message: "slow down", StatusCode: 429, ResponseHeaders: provider.Headers{"retry-after": "20"}}
	fakes := newFakes(map[string]script{"a": {err: limited}, "b": {}})
	r, clk := newTestRouter(fakes)
	r.Generate(context.Background(), chatCall())

	clk.advance(19 * time.Second)
	if served, _, _ := r.Generate(context.Background(), chatCall()); served.Endpoint.Upstream != "b" || fakes.count("a") != 1 {
		t.Fatalf("a is cooling down for 20s: served by %s, a called %d times", served.Endpoint.Upstream, fakes.count("a"))
	}
	fakes.set("a", script{})
	clk.advance(time.Second)
	if served, _, _ := r.Generate(context.Background(), chatCall()); served.Endpoint.Upstream != "a" {
		t.Errorf("after 20s a serves again, got %s", served.Endpoint.Upstream)
	}
}

func TestBadKeyOpensCircuitAtOnce(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {err: badKey}, "b": {}})
	r, _ := newTestRouter(fakes)
	r.Generate(context.Background(), chatCall())
	r.Generate(context.Background(), chatCall())
	if fakes.count("a") != 1 {
		t.Errorf("a broken key is tried once, then left alone: %d calls", fakes.count("a"))
	}
}

func TestSticky(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {err: serverError}, "b": {}, "c": {}})
	r, _ := newTestRouter(fakes)
	call := chatCall()
	call.Conversation = "chat-1"

	r.Generate(context.Background(), call) // a fails, b serves
	fakes.set("a", script{})
	if served, _, _ := r.Generate(context.Background(), call); served.Endpoint.Upstream != "b" {
		t.Fatalf("turn 2 stays on b though a is back, got %s", served.Endpoint.Upstream)
	}
	fakes.set("b", script{err: serverError})
	r.Generate(context.Background(), call) // b fails, a serves
	fakes.set("b", script{})
	if served, _, _ := r.Generate(context.Background(), call); served.Endpoint.Upstream != "a" {
		t.Errorf("after b failed the conversation moved to a, got %s", served.Endpoint.Upstream)
	}
}

func TestToolsNeverReachAToollessEndpoint(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {}})
	r, _ := newTestRouter(fakes)
	call := chatCall()
	call.Model = "acme/notools"
	call.Options.Tools = []provider.Tool{provider.FunctionTool{Name: "search"}}
	_, _, err := r.Generate(context.Background(), call)
	if Classify(err).Class != ClassNoEndpoint || fakes.count("a") != 0 {
		t.Fatalf("got %v, a called %d times", err, fakes.count("a"))
	}
}

func TestIdleTimeoutAfterCommit(t *testing.T) {
	quiet := `{"name":"quiet","models":["*"],"defaults":{"timeouts":{"idle":"50ms"}}}`
	fakes := newFakes(map[string]script{"a": {parts: []provider.StreamPart{provider.TextDelta{ID: "t", Delta: "x"}}, hang: true}})
	r, _ := newTestRouter(fakes)
	call := chatCall()
	call.PolicyName, call.PolicyHash, call.PolicyBody = "", inlineHash(t, quiet), []byte(quiet)

	_, parts, err := r.Stream(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	got := drain(parts)
	last, isErr := got[len(got)-1].(provider.ErrorPart)
	if !isErr || Classify(last.Err).Class != ClassTimeout {
		t.Fatalf("a stream that goes quiet ends with a timeout error, got %v", got)
	}
	if <-fakes.ended != "a" {
		t.Error("and the upstream call is closed")
	}
}

func TestCallerHangUpBeforeFirstToken(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {hang: true}, "b": {}})
	r, _ := newTestRouter(fakes)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	_, _, err := r.Stream(ctx, chatCall())
	if Classify(err).Class != ClassCancelled || fakes.count("b") != 0 {
		t.Fatalf("a caller who left gets no fallback: %v, b called %d", err, fakes.count("b"))
	}
}

func TestSameEndpointRetriedWhenItsTheLastOne(t *testing.T) {
	sameEndpointBackoff = func() time.Duration { return 0 }
	fakes := newFakes(map[string]script{"a": {err: serverError}})
	r, _ := newTestRouter(fakes)
	call := chatCall()
	call.Caller, call.Tenant = "market", "market:acct:1" // market's ceiling has only a
	call.PolicyName = "default"
	_, _, err := r.Generate(context.Background(), call)
	if fakes.count("a") != 3 || Classify(err).Class != ClassNoEndpoint {
		t.Errorf("the one endpoint left gets the whole budget of 3: %d calls, %v", fakes.count("a"), err)
	}
}

// With a at concurrency 1, a second request in parallel doesn't wait for
// it: after the limiter's wait it goes to b.
func TestSaturatedUpstreamIsSkipped(t *testing.T) {
	limit.MaxWait = 20 * time.Millisecond
	oneAtATime := func(u *upstream.Upstream) {
		if u.ID == "a" {
			u.Limits.Concurrency = 1
		}
	}
	fakes := newFakes(map[string]script{"a": {parts: textParts, hang: true}, "b": {parts: textParts}})
	r, _ := newTestRouter(fakes)
	r.Snapshots = threeUpstreams(oneAtATime)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, parts, err := r.Stream(ctx, chatCall())
	if err != nil || first.Endpoint.Upstream != "a" {
		t.Fatal(first, err)
	}
	second, _, err := r.Generate(context.Background(), chatCall())
	if err != nil || second.Endpoint.Upstream != "b" || len(second.Attempts) != 0 {
		t.Fatalf("want b, with no failed attempt counted, got %+v %v", second, err)
	}
	cancel()
	drain(parts)
}
