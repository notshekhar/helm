package route

import (
	"context"
	"testing"
)

// oboe's ceiling has a and b; a policy naming c can't reach it.
func TestInlinePolicyCantEscapeTheCeiling(t *testing.T) {
	escape := `{"name":"escape","models":["*"],"rules":[{"name":"r","match":{},"endpoints":["c"]}]}`
	fakes := newFakes(map[string]script{"a": {}, "b": {}, "c": {}})
	r, _ := newTestRouter(fakes)
	call := Call{Caller: "oboe", Tenant: "oboe:user:1", PolicyHash: inlineHash(t, escape), PolicyBody: []byte(escape), Model: "acme/chat-1", Options: hello()}

	_, _, err := r.Generate(context.Background(), call)
	if Classify(err).Class != ClassNoEndpoint || fakes.count("c") != 0 {
		t.Fatalf("got %v; c was called %d times", err, fakes.count("c"))
	}
}

func TestCallerRules(t *testing.T) {
	inline := `{"name":"mine","models":["*"]}`
	cases := map[string]struct {
		call Call
		want Class
	}{
		"tenant outside the ceiling": {Call{Caller: "oboe", Tenant: "internal:me", PolicyName: "default"}, ClassTenantForbidden},
		"no tenant":                  {Call{Caller: "oboe", PolicyName: "default"}, ClassInvalidRequest},
		"no policy":                  {Call{Caller: "oboe", Tenant: "oboe:1"}, ClassInvalidRequest},
		"unknown policy":             {Call{Caller: "oboe", Tenant: "oboe:1", PolicyName: "nope"}, ClassUnknownPolicy},
		"market may not send inline": {Call{Caller: "market", Tenant: "market:1", PolicyHash: "sha256:x", PolicyBody: []byte(inline)}, ClassInlineForbidden},
		"hash helm hasn't seen":      {Call{Caller: "oboe", Tenant: "oboe:1", PolicyHash: "sha256:abc"}, ClassPolicyHash},
		"invalid inline policy":      {Call{Caller: "oboe", Tenant: "oboe:1", PolicyHash: "sha256:x", PolicyBody: []byte(`{"name":"x","models":[]}`)}, ClassInvalidPolicy},
		"model outside the policy":   {Call{Caller: "oboe", Tenant: "oboe:1", PolicyName: "default", Model: "acme/nope"}, ClassUnknownModel},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, _ := newTestRouter(newFakes(map[string]script{}))
			if tc.call.Model == "" {
				tc.call.Model = "acme/chat-1"
			}
			tc.call.Options = hello()
			_, _, err := r.Generate(context.Background(), tc.call)
			if got := Classify(err).Class; got != tc.want {
				t.Errorf("got %s (%v), want %s", got, err, tc.want)
			}
		})
	}
}
