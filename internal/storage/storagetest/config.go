package storagetest

import (
	"errors"
	"testing"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

var gateway = upstream.Upstream{ID: "gw", Adapter: "openaicompat", BaseURL: "https://gw.example", Credential: "env:K",
	CatalogKey: "gw", Free: true, Options: upstream.Options{Reasoning: "openrouter", ReportCost: true},
	Limits: upstream.Limits{Concurrency: 8, RPM: 60, TPM: 1000}, Enabled: true}

func seedOnlyFillsEmptyTables(t *testing.T, s storage.Store) {
	ups, _ := upstream.DefaultSeed()
	ceilings, _ := caller.DefaultCeilings()
	bodies, _ := policy.SeedBodies()
	seeds := map[string]func() (int, error){
		"upstreams": func() (int, error) { return s.SeedUpstreams(ctx, ups) },
		"callers":   func() (int, error) { return s.SeedCallers(ctx, ceilings) },
		"policies":  func() (int, error) { return s.SeedPolicies(ctx, bodies) },
	}
	for what, seed := range seeds {
		if n, err := seed(); err != nil || n == 0 {
			t.Fatalf("first %s seed wrote %d: %v", what, n, err)
		}
		if n, err := seed(); err != nil || n != 0 {
			t.Fatalf("a second %s seed wrote %d: %v", what, n, err)
		}
	}
}

// Every field of an upstream survives, the list is in id order, and the
// switch flips.
func upstreamsRoundTrip(t *testing.T, s storage.Store) {
	other := gateway
	other.ID, other.Free, other.Options, other.Limits = "alpha", false, upstream.Options{}, upstream.Limits{}
	must(t, s.PutUpstream(ctx, gateway))
	must(t, s.PutUpstream(ctx, other))
	got, err := s.ListUpstreams(ctx)
	must(t, err)
	if len(got) != 2 || got[0] != other || got[1] != gateway {
		t.Fatalf("got %+v", got)
	}
	must(t, s.SetUpstreamEnabled(ctx, "gw", false))
	if got, _ := s.ListUpstreams(ctx); got[1].Enabled {
		t.Error("the switch didn't flip")
	}
	if err := s.SetUpstreamEnabled(ctx, "nobody", true); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("toggling no upstream: %v", err)
	}
}

// Explicit models keep their details, replace by public id, and go with
// their upstream.
func upstreamModels(t *testing.T, s storage.Store) {
	must(t, s.PutUpstream(ctx, gateway))
	ctxLen := 200_000
	row := catalog.Explicit{Model: "anthropic/claude-sonnet-5-5", UpstreamModel: "claude-sonnet-5-5", Limits: &catalog.LimitsPatch{Context: &ctxLen}}
	must(t, s.PutUpstreamModel(ctx, "gw", row, ""))
	row.UpstreamModel = "claude-sonnet-5-5-new"
	must(t, s.PutUpstreamModel(ctx, "gw", row, ""))
	all, err := s.UpstreamModels(ctx)
	must(t, err)
	if got := all["gw"]; len(got) != 1 || got[0].UpstreamModel != "claude-sonnet-5-5-new" || got[0].Limits == nil || *got[0].Limits.Context != ctxLen {
		t.Fatalf("got %+v", all)
	}
	if err := s.DeleteUpstreamModel(ctx, "gw", "anthropic/nope"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("deleting a missing row: %v", err)
	}
	must(t, s.DeleteUpstreamModel(ctx, "gw", row.Model))
}

func policyVersions(t *testing.T, s storage.Store) {
	bodies, _ := policy.SeedBodies()
	_, err := s.SeedPolicies(ctx, bodies)
	must(t, err)
	v, err := s.SavePolicy(ctx, "default", []byte(`{"name":"default","models":["x/*"]}`), "narrow", "")
	if err != nil || v != 2 {
		t.Fatalf("save: v%d %v", v, err)
	}
	if named, _ := s.NamedPolicies(ctx); len(named) != 1 || named[0].Models[0] != "x/*" {
		t.Fatalf("the head is the new version: %+v", named)
	}
	must(t, s.SetPolicyHead(ctx, "default", 1))
	if named, _ := s.NamedPolicies(ctx); named[0].Models[0] != "*" {
		t.Fatal("rollback didn't move the head")
	}
	if err := s.SetPolicyHead(ctx, "default", 9); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("rollback to a version never saved: %v", err)
	}
	versions, _ := s.PolicyVersions(ctx, "default")
	if len(versions) != 2 || versions[0].Version != 2 || versions[0].Note != "narrow" {
		t.Errorf("versions, newest first: %+v", versions)
	}
	if heads, _ := s.PolicyHeads(ctx); len(heads) != 1 || heads[0].Version != 1 {
		t.Errorf("heads: %+v", heads)
	}
}

// The editor shows the operator's own layout, not the database's.
func policyBodyKeptAsWritten(t *testing.T, s storage.Store) {
	body := "{\n  \"name\": \"p\",\n  \"models\": [\"*\"],\n  \"description\": \"x\"\n}"
	_, err := s.SavePolicy(ctx, "p", []byte(body), "", "")
	must(t, err)
	if heads, _ := s.PolicyHeads(ctx); string(heads[0].Body) != body {
		t.Errorf("body changed:\n%s", heads[0].Body)
	}
}

func callerSecrets(t *testing.T, s storage.Store) {
	ceilings, _ := caller.DefaultCeilings()
	_, err := s.SeedCallers(ctx, ceilings)
	must(t, err)
	if got, _ := s.Ceilings(ctx); !got["oboe"].InlinePolicies || got["market"].InlinePolicies {
		t.Fatalf("ceilings round trip: %+v", got)
	}
	for i, want := range []int{1, 2} {
		if n, err := s.AddCallerSecret(ctx, "oboe", caller.Hash{byte(i + 1)}); err != nil || n != want {
			t.Fatalf("secret %d: slot %d %v", i, n, err)
		}
	}
	if _, err := s.AddCallerSecret(ctx, "oboe", caller.Hash{9}); !errors.Is(err, storage.ErrSecretSlotsFull) {
		t.Errorf("a third secret: %v", err)
	}
	if _, err := s.AddCallerSecret(ctx, "nobody", caller.Hash{8}); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("a secret for no caller: %v", err)
	}
	must(t, s.RemoveCallerSecret(ctx, "oboe", 1))
	if n, err := s.AddCallerSecret(ctx, "oboe", caller.Hash{7}); err != nil || n != 1 {
		t.Errorf("the freed slot is reused: %d %v", n, err)
	}
	if secrets, _ := s.CallerSecrets(ctx); len(secrets) != 2 || secrets[0].Hash != (caller.Hash{7}) {
		t.Errorf("secrets, by caller then slot: %+v", secrets)
	}
	if list, _ := s.ListCallers(ctx); len(list) != 3 || list[0].ID != "internal" || len(list[2].Secrets) != 2 {
		t.Errorf("callers by id, with their slots: %+v", list)
	}
}

func overrides(t *testing.T, s storage.Store) {
	price := catalog.MicroUSD(0)
	patch := catalog.Override{Hidden: true, Price: &catalog.PricePatch{Input: &price}}
	must(t, s.PutOverride(ctx, "endpoint:a/b@gw", patch, "broken", ""))
	must(t, s.PutOverride(ctx, "endpoint:a/b@gw", catalog.Override{DisplayName: "B"}, "renamed", ""))
	list, err := s.ListOverrides(ctx)
	must(t, err)
	if len(list) != 1 || list[0].Patch.DisplayName != "B" || list[0].Patch.Hidden || list[0].Note != "renamed" {
		t.Fatalf("a put replaces the patch: %+v", list)
	}
	if all, _ := s.CatalogOverrides(ctx); all["endpoint:a/b@gw"].DisplayName != "B" {
		t.Errorf("by key: %+v", all)
	}
	must(t, s.DeleteOverride(ctx, "endpoint:a/b@gw"))
	if err := s.DeleteOverride(ctx, "endpoint:a/b@gw"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("deleting twice: %v", err)
	}
}

func credentials(t *testing.T, s storage.Store) {
	must(t, s.PutUpstream(ctx, gateway))
	must(t, s.PutCredential(ctx, "gw", "sealed-1", "1234", ""))
	must(t, s.PutCredential(ctx, "gw", "sealed-2", "5678", ""))
	if list, _ := s.ListCredentials(ctx); len(list) != 1 || list[0].Last4 != "5678" {
		t.Fatalf("one key per upstream, the newest: %+v", list)
	}
	must(t, s.ResealCredential(ctx, "gw", "sealed-3"))
	if sealed, _ := s.SealedCredentials(ctx); len(sealed) != 1 || sealed[0].Value != "sealed-3" {
		t.Errorf("resealed: %+v", sealed)
	}
}

func inlinePolicies(t *testing.T, s storage.Store) {
	body := []byte(`{"name":"chat","models":["*"]}`)
	must(t, s.SeenInline(ctx, "sha256:aa", "oboe", "chat", body))
	must(t, s.SeenInline(ctx, "sha256:aa", "oboe", "chat", body)) // again: one row
	must(t, s.TouchInline(ctx, "sha256:aa"))
	list, err := s.ListInline(ctx)
	must(t, err)
	if len(list) != 1 || list[0].Caller != "oboe" || string(list[0].Body) != string(body) || list[0].LastSeen.Before(list[0].FirstSeen) {
		t.Fatalf("got %+v", list)
	}
	if _, err := s.Inline(ctx, "sha256:none"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("an unseen hash: %v", err)
	}
}
