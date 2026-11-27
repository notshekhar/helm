package storage

import (
	"context"
	"strings"
	"testing"
)

type fakeDriver struct{ got *string }

func (d fakeDriver) Open(_ context.Context, url string, _ Options) (Store, error) {
	*d.got = url
	return nil, nil
}

func TestOpenPicksTheDriverByScheme(t *testing.T) {
	var got string
	Register("faketest", fakeDriver{&got})
	if _, err := Open(context.Background(), "faketest://here/db", Options{}); err != nil || got != "faketest://here/db" {
		t.Fatalf("opened %q: %v", got, err)
	}
	_, err := Open(context.Background(), "nosuch://user:hunter2@host/db", Options{})
	if err == nil || !strings.Contains(err.Error(), `no driver for "nosuch"`) || !strings.Contains(err.Error(), "faketest") {
		t.Errorf("an unknown scheme names what's there: %v", err)
	}
	if _, err := Open(context.Background(), "just-a-path", Options{}); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("no scheme: %v", err)
	}
	if _, err := Open(context.Background(), "::bad://user:hunter2@x", Options{}); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("a password must never reach an error: %v", err)
	}
}

func TestRegisterTwicePanics(t *testing.T) {
	Register("twice", fakeDriver{new(string)})
	defer func() {
		if recover() == nil {
			t.Error("a second driver for one scheme must panic")
		}
	}()
	Register("twice", fakeDriver{new(string)})
}
