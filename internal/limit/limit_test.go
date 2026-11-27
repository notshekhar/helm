package limit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/upstream"
)

func limited(l upstream.Limits) upstream.Upstream { return upstream.Upstream{ID: "u", Limits: l} }

func init() { MaxWait = 50 * time.Millisecond }

func TestNoLimitsNeverWaits(t *testing.T) {
	l := New(time.Now)
	for range 1000 {
		release, err := l.Acquire(context.Background(), limited(upstream.Limits{}), 1e9)
		if err != nil {
			t.Fatal(err)
		}
		release(0)
	}
}

func TestConcurrency(t *testing.T) {
	l := New(time.Now)
	up := limited(upstream.Limits{Concurrency: 1})
	release, err := l.Acquire(context.Background(), up, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Acquire(context.Background(), up, 0); !errors.Is(err, ErrSaturated) {
		t.Fatalf("a second request at concurrency 1 is saturated: %v", err)
	}
	release(0)
	release(0)                                                        // releasing twice must not free a second slot
	if _, err := l.Acquire(context.Background(), up, 0); err != nil { // held, not released
		t.Fatalf("free again after release: %v", err)
	}
	if _, err := l.Acquire(context.Background(), up, 0); !errors.Is(err, ErrSaturated) {
		t.Fatal("a double release must not have freed two slots")
	}
}

func TestRequestsPerMinute(t *testing.T) {
	l := New(time.Now)
	up := limited(upstream.Limits{RPM: 2})
	for range 2 {
		if _, err := l.Acquire(context.Background(), up, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Acquire(context.Background(), up, 0); !errors.Is(err, ErrSaturated) {
		t.Fatalf("the third request in a minute waits 30s, past MaxWait: %v", err)
	}
}

// tpm charges the estimate up front and settles with what was used.
func TestTokensSettle(t *testing.T) {
	l := New(time.Now)
	up := limited(upstream.Limits{TPM: 1000})
	release, err := l.Acquire(context.Background(), up, 900)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Acquire(context.Background(), up, 900); !errors.Is(err, ErrSaturated) {
		t.Fatal("900 + 900 is over 1000/min")
	}
	release(100) // it only used 100: 800 come back
	if _, err := l.Acquire(context.Background(), up, 800); err != nil {
		t.Errorf("after settling, 800 fit: %v", err)
	}
}

func TestChangedLimitsStartFresh(t *testing.T) {
	l := New(time.Now)
	l.Acquire(context.Background(), limited(upstream.Limits{Concurrency: 1}), 0)
	if _, err := l.Acquire(context.Background(), limited(upstream.Limits{Concurrency: 2}), 0); err != nil {
		t.Errorf("raising the limit takes effect: %v", err)
	}
}

func TestCancelledWhileWaiting(t *testing.T) {
	l := New(time.Now)
	up := limited(upstream.Limits{Concurrency: 1})
	l.Acquire(context.Background(), up, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.Acquire(ctx, up, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestLoad(t *testing.T) {
	l := New(time.Now)
	up := limited(upstream.Limits{Concurrency: 4})
	l.Acquire(context.Background(), up, 0)
	if got := l.Load("u"); got != 0.25 {
		t.Errorf("1 of 4 in flight: %v", got)
	}
	if l.Load("unlimited") != 0 {
		t.Error("no limit, never busy")
	}
}
