package route

import "testing"

func TestMenuGreysOutAModelWhoseEndpointsAreAllDown(t *testing.T) {
	r, _ := newTestRouter(newFakes(nil))
	availability := func() map[string]bool {
		listings, err := r.Menu(chatCall())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, l := range listings {
			out[string(l.Model)] = l.Available
		}
		return out
	}
	if got := availability(); !got["acme/chat-1"] || !got["acme/notools"] {
		t.Fatalf("before: %v", got)
	}
	r.health.Broken("acme/notools@a") // its only endpoint
	r.health.Broken("acme/chat-1@a")  // one of three
	if got := availability(); !got["acme/chat-1"] || got["acme/notools"] {
		t.Fatalf("after: %v", got)
	}
}
