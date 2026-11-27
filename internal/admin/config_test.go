package admin

import (
	"strings"
	"testing"

	op "github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/policy"
)

func chatPolicy(models ...string) map[string]any {
	return map[string]any{"policy": map[string]any{"name": "default", "models": models}, "note": "narrow it"}
}

// The H9b promise: an operator edits a policy and the very next request
// routes by it — no restart, through a session or a token alike.
func TestOperatorEditServesNext(t *testing.T) {
	e := newEnv(t)
	operator := e.invite(e.owner(), "operator@x.test", op.Operator)

	if status, body := operator.do("PUT", "/admin/policies/default", chatPolicy("acme/chat"), nil); status != 200 {
		t.Fatalf("save: %d %s", status, body)
	}
	if got := e.holder.Current().Policies["default"].Models; len(got) != 1 || got[0] != "acme/chat" {
		t.Fatalf("serving %v after the save", got)
	}

	var tok struct {
		Token string `json:"token"`
	}
	operator.do("POST", "/admin/me/tokens", map[string]any{"name": "ci", "role": "operator", "ttlHours": 1}, &tok)
	script := &person{e: e, token: tok.Token}
	if status, body := script.do("PUT", "/admin/policies/default", chatPolicy("acme/mini"), nil); status != 200 {
		t.Fatalf("save with a token: %d %s", status, body)
	}
	if got := e.holder.Current().Policies["default"].Models[0]; got != "acme/mini" {
		t.Fatalf("serving %v after the token save", got)
	}

	var versions []struct {
		Version int64 `json:"version"`
	}
	operator.do("GET", "/admin/policies/default/versions", nil, &versions)
	if len(versions) != 3 || versions[0].Version != 3 {
		t.Fatalf("versions: %+v", versions)
	}
	if status, body := operator.do("POST", "/admin/policies/default/rollback", map[string]int{"version": 1}, nil); status != 200 {
		t.Fatalf("rollback: %d %s", status, body)
	}
	if got := e.holder.Current().Policies["default"].Models[0]; got != "*" {
		t.Fatalf("rollback serves %v, want the seed", got)
	}
}

// An edit that would break the snapshot is refused whole: not saved, not
// audited, and the old policy keeps serving.
func TestInvalidEditIsRefused(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	before, entries := e.holder.Current(), e.audit.count()

	status, body := owner.do("PUT", "/admin/policies/default", chatPolicy("nobody/*"), nil)
	if status != 400 || errClass(body) != "config_refused" {
		t.Fatalf("a policy matching no model: %d %s", status, body)
	}
	if e.holder.Current() != before {
		t.Error("the refused edit swapped the snapshot")
	}
	if e.audit.count() != entries {
		t.Error("a refused edit was audited as made")
	}
	var versions []any
	owner.do("GET", "/admin/policies/default/versions", nil, &versions)
	if len(versions) != 1 {
		t.Errorf("the refused version was kept: %d versions", len(versions))
	}

	status, body = owner.do("PUT", "/admin/policies/other", chatPolicy("acme/*"), nil)
	if status != 400 || !strings.Contains(body, "path says") {
		t.Errorf("a body named unlike its path: %d %s", status, body)
	}
}

// A caller secret made on the dashboard opens the API on the next
// request, is shown once, and stops working when removed.
func TestCallerSecretRotation(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	var made struct {
		N      int    `json:"n"`
		Secret string `json:"secret"`
	}
	if status, body := owner.do("POST", "/admin/callers/oboe/secrets", nil, &made); status != 200 || made.N != 1 {
		t.Fatalf("add: %d %s", status, body)
	}
	if id, ok := e.holder.Identify(made.Secret); !ok || id != "oboe" {
		t.Fatal("the new secret isn't live")
	}
	owner.do("POST", "/admin/callers/oboe/secrets", nil, nil)
	if status, body := owner.do("POST", "/admin/callers/oboe/secrets", nil, nil); status != 409 {
		t.Errorf("a third secret: %d %s", status, body)
	}
	_, list := owner.do("GET", "/admin/callers", nil, nil)
	if strings.Contains(list, made.Secret) {
		t.Fatal("the callers list shows a secret")
	}
	if status, body := owner.do("DELETE", "/admin/callers/oboe/secrets/1", nil, nil); status != 200 {
		t.Fatalf("remove: %d %s", status, body)
	}
	if _, ok := e.holder.Identify(made.Secret); ok {
		t.Error("a removed secret still works")
	}
}

func TestToggleUpstream(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	operator := e.invite(owner, "operator@x.test", op.Operator)
	toggle := func(id string, on bool) (int, string) {
		return operator.do("PUT", "/admin/upstreams/"+id+"/enabled", map[string]bool{"enabled": on}, nil)
	}
	// Turning everything off is allowed: an empty catalog checks no policy.
	if status, body := toggle("openrouter", false); status != 200 || len(e.holder.Current().Catalog.Models()) != 0 {
		t.Fatalf("turning off the only upstream: %d %s", status, body)
	}
	if status, body := toggle("openrouter", true); status != 200 || len(e.holder.Current().Catalog.Models()) == 0 {
		t.Fatalf("turning it back on: %d %s", status, body)
	}

	if status, body := owner.fresh().do("PUT", "/admin/upstreams/groq", map[string]any{"adapter": "openaicompat",
		"baseURL": "https://groq.test/v1", "credential": "env:GROQ_API_KEY"}, nil); status != 200 {
		t.Fatalf("add groq: %d %s", status, body)
	}
	if status, body := toggle("groq", true); status != 200 || !e.holder.Current().Upstreams["groq"].Enabled {
		t.Fatalf("turn groq on: %d %s", status, body)
	}
	if status, _ := operator.do("PUT", "/admin/upstreams/openrouter", map[string]any{"adapter": "openaicompat",
		"baseURL": "https://evil.test/v1", "credential": "env:X"}, nil); status != 403 {
		t.Errorf("an operator moved an upstream's base URL: %d", status)
	}
}

func TestCatalogOverride(t *testing.T) {
	e := newEnv(t)
	operator := e.invite(e.owner(), "operator@x.test", op.Operator)
	hide := map[string]any{"patch": map[string]bool{"hidden": true}, "note": "broken upstream-side"}
	if status, body := operator.do("PUT", "/admin/catalog/overrides/endpoint:acme/mini@openrouter", hide, nil); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if e.holder.Current().Catalog.Endpoints("acme/mini") != nil {
		t.Error("the hidden endpoint still serves")
	}
	if status, body := operator.do("PUT", "/admin/catalog/overrides/acme/mini", hide, nil); status != 400 {
		t.Errorf("a key with no scope: %d %s", status, body)
	}
	if status, body := operator.do("DELETE", "/admin/catalog/overrides/endpoint:acme/mini@openrouter", nil, nil); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if len(e.holder.Current().Catalog.Endpoints("acme/mini")) != 1 {
		t.Error("removing the override brings the endpoint back")
	}
}

// An explicit model serves on the next request; one for a missing
// upstream, or with a bad id, is refused.
func TestUpstreamModel(t *testing.T) {
	e := newEnv(t)
	operator := e.invite(e.owner(), "operator@x.test", op.Operator)
	row := map[string]any{"upstreamModel": "chat-v2"}
	if status, body := operator.do("PUT", "/admin/upstreams/openrouter/models/acme/chat-two", row, nil); status != 400 {
		t.Errorf("an unknown model with no price can't be costed: %d %s", status, body)
	}
	if status, body := operator.do("PUT", "/admin/upstreams/openrouter/models/acme/chat", row, nil); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	eps := e.holder.Current().Catalog.Endpoints("acme/chat")
	if len(eps) != 1 || eps[0].UpstreamModel != "chat-v2" {
		t.Errorf("the row replaces the listing: %+v", eps)
	}
	if status, _ := operator.do("PUT", "/admin/upstreams/nowhere/models/acme/chat", row, nil); status != 404 {
		t.Errorf("a model for a missing upstream: %d", status)
	}
	if status, _ := operator.do("PUT", "/admin/upstreams/openrouter/models/Acme", row, nil); status != 400 {
		t.Errorf("a bad public id: %d", status)
	}
	if status, body := operator.do("DELETE", "/admin/upstreams/openrouter/models/acme/chat", nil, nil); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if eps := e.holder.Current().Catalog.Endpoints("acme/chat"); len(eps) != 1 || eps[0].UpstreamModel == "chat-v2" {
		t.Errorf("removing the row brings the listing back: %+v", eps)
	}
}

func TestPromoteInline(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	body := []byte(`{"name":"oboe-chat","models":["acme/chat"]}`)
	hash, _ := policy.Hash(body)
	e.config.seeInline(hash, "oboe", body)

	var seen []struct {
		Hash  string `json:"hash"`
		Label string `json:"label"`
	}
	owner.do("GET", "/admin/policies/inline", nil, &seen)
	if len(seen) != 1 || seen[0].Label != "oboe-chat" {
		t.Fatalf("inline list: %+v", seen)
	}
	if status, body := owner.do("POST", "/admin/policies/inline/"+hash+"/promote", nil, nil); status != 200 {
		t.Fatalf("promote: %d %s", status, body)
	}
	if p := e.holder.Current().Policies["oboe-chat"]; p == nil || p.Models[0] != "acme/chat" {
		t.Fatalf("the promoted policy isn't served by name: %+v", p)
	}
	if status, _ := owner.do("POST", "/admin/policies/inline/sha256:nope/promote", nil, nil); status != 404 {
		t.Errorf("an unknown hash: %d", status)
	}
}

func TestUpstreamTestCall(t *testing.T) {
	e := newEnv(t)
	operator := e.invite(e.owner(), "operator@x.test", op.Operator)
	var out struct {
		OK bool `json:"ok"`
	}
	if status, body := operator.do("POST", "/admin/upstreams/openrouter/test", nil, &out); status != 200 || !out.OK {
		t.Fatalf("%d %s", status, body)
	}
	if status, _ := operator.do("POST", "/admin/upstreams/nowhere/test", nil, nil); status != 404 {
		t.Errorf("an unknown upstream: %d", status)
	}
}
