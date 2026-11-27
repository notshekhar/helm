package server

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/wire"
)

func TestRunStopsCleanlyOnCancel(t *testing.T) {
	s, _ := newTestServer(t, fakeDB{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, Addrs{API: "127.0.0.1:0", Admin: "127.0.0.1:0"}, time.Second) }()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("clean shutdown returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestRunFailsWhenAPortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()

	s, _ := newTestServer(t, fakeDB{})
	err = s.Run(context.Background(), Addrs{API: "127.0.0.1:0", Admin: taken.Addr().String()}, time.Second)
	if err == nil || !strings.Contains(err.Error(), "address already in use") {
		t.Fatalf("want a bind error, got %v", err)
	}
}

// A request already running when shutdown starts gets to finish.
func TestShutdownLetsInFlightRequestsFinish(t *testing.T) {
	s, _ := newTestServer(t, fakeDB{})
	started, release := make(chan struct{}), make(chan struct{})
	slow := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go slow.Serve(l)

	result := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + l.Addr().String())
		if err != nil {
			result <- 0
			return
		}
		resp.Body.Close()
		result <- resp.StatusCode
	}()
	<-started

	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- s.shutdown(context.Background(), []*http.Server{slow}, 5*time.Second) }()
	time.Sleep(50 * time.Millisecond) // shutdown is now waiting on the request
	close(release)

	if code := <-result; code != http.StatusNoContent {
		t.Fatalf("in-flight request got %d, want 204", code)
	}
	if err := <-shutdownDone; err != nil {
		t.Fatal(err)
	}
	if !s.draining.Load() {
		t.Fatal("shutdown must mark the server as draining")
	}
}

// A stream still open when the drain runs out ends with a shutdown error
// and the summary, on both surfaces, and its upstream call is closed.
func TestDrainEndsOpenStreamsWithShutdown(t *testing.T) {
	cases := map[string]struct {
		path, body string
		class      func(t *testing.T, events []event) string
	}{
		"native": {"/v1/stream", hiRequest, nativeErrorClass},
		"openai": {"/v1/chat/completions", `{"model":"vendor/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`, openaiErrorClass},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeUpstream{reply: textReply[:1], gone: make(chan struct{})}
			s, secret := modelServer(t, startFake(t, fake))
			srv := &http.Server{Handler: s.APIHandler()}
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			go srv.Serve(l)

			req, _ := http.NewRequest("POST", "http://"+l.Addr().String()+tc.path, strings.NewReader(tc.body))
			setCallHeaders(req, secret)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body := bufio.NewReader(resp.Body)
			body.ReadString('\n') // the stream is live, and the upstream never finishes

			go s.shutdown(context.Background(), []*http.Server{srv}, 100*time.Millisecond)
			events := readEvents(t, body)

			if class := tc.class(t, events); class != "shutdown" {
				t.Fatalf("last error class %q, want shutdown; events %v", class, events)
			}
			select {
			case <-fake.gone:
			case <-time.After(5 * time.Second):
				t.Fatal("the upstream call was still open after the cutoff")
			}
		})
	}
}

// nativeErrorClass is the class of the last error event, checking the
// summary after it says shutdown.
func nativeErrorClass(t *testing.T, events []event) string {
	t.Helper()
	if got := summaryOf(t, events).Status; got != "shutdown" {
		t.Fatalf("summary status %q, want shutdown", got)
	}
	var class string
	for _, e := range events {
		if e.name == "error" {
			var se wire.StreamError
			json.Unmarshal([]byte(e.data), &se)
			class = se.Class
		}
	}
	return class
}

// openaiErrorClass is the class of the last {"error":…} chunk.
func openaiErrorClass(t *testing.T, events []event) string {
	t.Helper()
	var class string
	for _, e := range events {
		var chunk struct {
			Error *wire.StreamError `json:"error"`
		}
		if json.Unmarshal([]byte(e.data), &chunk) == nil && chunk.Error != nil {
			class = chunk.Error.Class
		}
	}
	return class
}
