package admin

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

// fakeConfig is helm's config tables in memory. It is both what the
// admin API writes (the three stores) and what the reloader reads
// (reload.Source), and its atomic rolls a failed change back — as
// Postgres would — so a refused edit leaves nothing behind.
type fakeConfig struct {
	mu    sync.Mutex
	state configState
}

type configState struct {
	upstreams map[string]upstream.Upstream
	versions  map[string][]storage.PolicyVersion // oldest first
	heads     map[string]int64
	ceilings  map[caller.ID]caller.Ceiling
	secrets   map[caller.ID]map[int]caller.Hash
	overrides map[string]storage.CatalogOverride
	inline    map[string]storage.InlinePolicy
	models    map[modelKey]catalog.Explicit
}

// modelKey is upstream_models' primary key.
type modelKey struct {
	upstream string
	model    catalog.ModelID
}

func (s configState) clone() configState {
	secrets := map[caller.ID]map[int]caller.Hash{}
	for id, slots := range s.secrets {
		secrets[id] = maps.Clone(slots)
	}
	versions := map[string][]storage.PolicyVersion{}
	for name, vs := range s.versions {
		versions[name] = slices.Clone(vs)
	}
	return configState{upstreams: maps.Clone(s.upstreams), versions: versions, heads: maps.Clone(s.heads),
		ceilings: maps.Clone(s.ceilings), secrets: secrets, overrides: maps.Clone(s.overrides), inline: maps.Clone(s.inline), models: maps.Clone(s.models)}
}

func newFakeConfig(ups []upstream.Upstream, bodies [][]byte, ceilings map[caller.ID]caller.Ceiling) *fakeConfig {
	f := &fakeConfig{state: configState{upstreams: map[string]upstream.Upstream{}, versions: map[string][]storage.PolicyVersion{},
		heads: map[string]int64{}, ceilings: maps.Clone(ceilings), secrets: map[caller.ID]map[int]caller.Hash{},
		overrides: map[string]storage.CatalogOverride{}, inline: map[string]storage.InlinePolicy{}, models: map[modelKey]catalog.Explicit{}}}
	for _, u := range ups {
		f.state.upstreams[u.ID] = u
	}
	for _, b := range bodies {
		p, err := policy.Parse(b)
		if err != nil {
			panic(err)
		}
		f.SavePolicy(context.Background(), p.Name, b, "seed", "")
	}
	return f
}

func (f *fakeConfig) atomic(ctx context.Context, fn func(context.Context) error) error {
	f.mu.Lock()
	saved := f.state.clone()
	f.mu.Unlock()
	err := fn(ctx)
	if err != nil {
		f.mu.Lock()
		f.state = saved
		f.mu.Unlock()
	}
	return err
}

func (f *fakeConfig) lock() func() { f.mu.Lock(); return f.mu.Unlock }

func (f *fakeConfig) ListUpstreams(context.Context) ([]upstream.Upstream, error) {
	defer f.lock()()
	return slices.SortedFunc(maps.Values(f.state.upstreams), func(a, b upstream.Upstream) int {
		return cmp.Compare(a.ID, b.ID)
	}), nil
}

func (f *fakeConfig) PutUpstream(_ context.Context, u upstream.Upstream) error {
	defer f.lock()()
	f.state.upstreams[u.ID] = u
	return nil
}

func (f *fakeConfig) SetUpstreamEnabled(_ context.Context, id string, enabled bool) error {
	defer f.lock()()
	u, ok := f.state.upstreams[id]
	if !ok {
		return notFoundf("no upstream %s", id)
	}
	u.Enabled = enabled
	f.state.upstreams[id] = u
	return nil
}

func (f *fakeConfig) PolicyHeads(context.Context) ([]storage.PolicyVersion, error) {
	defer f.lock()()
	var out []storage.PolicyVersion
	for _, name := range slices.Sorted(maps.Keys(f.state.heads)) {
		out = append(out, f.state.versions[name][f.state.heads[name]-1])
	}
	return out, nil
}

func (f *fakeConfig) NamedPolicies(ctx context.Context) ([]*policy.Policy, error) {
	heads, _ := f.PolicyHeads(ctx)
	var out []*policy.Policy
	for _, h := range heads {
		p, err := policy.Parse(h.Body)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (f *fakeConfig) PolicyVersions(_ context.Context, name string) ([]storage.PolicyVersion, error) {
	defer f.lock()()
	out := slices.Clone(f.state.versions[name])
	slices.Reverse(out)
	return out, nil
}

func (f *fakeConfig) SavePolicy(_ context.Context, name string, body []byte, note, by string) (int64, error) {
	defer f.lock()()
	v := int64(len(f.state.versions[name]) + 1)
	f.state.versions[name] = append(f.state.versions[name], storage.PolicyVersion{Name: name, Version: v, Body: body,
		Note: note, CreatedBy: by, CreatedAt: time.Unix(0, 0)})
	f.state.heads[name] = v
	return v, nil
}

func (f *fakeConfig) SetPolicyHead(_ context.Context, name string, version int64) error {
	defer f.lock()()
	if version < 1 || version > int64(len(f.state.versions[name])) {
		return notFoundf("no version %d of %s", version, name)
	}
	f.state.heads[name] = version
	return nil
}

func (f *fakeConfig) ListCallers(context.Context) ([]storage.CallerInfo, error) {
	defer f.lock()()
	var out []storage.CallerInfo
	for _, id := range slices.Sorted(maps.Keys(f.state.ceilings)) {
		info := storage.CallerInfo{ID: id, Ceiling: f.state.ceilings[id], Secrets: []storage.SecretSlot{}}
		for _, n := range slices.Sorted(maps.Keys(f.state.secrets[id])) {
			info.Secrets = append(info.Secrets, storage.SecretSlot{N: n})
		}
		out = append(out, info)
	}
	return out, nil
}

func (f *fakeConfig) Ceilings(context.Context) (map[caller.ID]caller.Ceiling, error) {
	defer f.lock()()
	return maps.Clone(f.state.ceilings), nil
}

func (f *fakeConfig) CallerSecrets(context.Context) ([]caller.Secret, error) {
	defer f.lock()()
	var out []caller.Secret
	for id, slots := range f.state.secrets {
		for _, h := range slots {
			out = append(out, caller.Secret{Caller: id, Hash: h})
		}
	}
	return out, nil
}

func (f *fakeConfig) PutCeiling(_ context.Context, id caller.ID, c caller.Ceiling) error {
	defer f.lock()()
	f.state.ceilings[id] = c
	return nil
}

func (f *fakeConfig) AddCallerSecret(_ context.Context, id caller.ID, hash caller.Hash) (int, error) {
	defer f.lock()()
	if _, ok := f.state.ceilings[id]; !ok {
		return 0, notFoundf("no caller %s", id)
	}
	if f.state.secrets[id] == nil {
		f.state.secrets[id] = map[int]caller.Hash{}
	}
	for n := 1; n <= 2; n++ {
		if _, taken := f.state.secrets[id][n]; !taken {
			f.state.secrets[id][n] = hash
			return n, nil
		}
	}
	return 0, storage.ErrSecretSlotsFull
}

func (f *fakeConfig) RemoveCallerSecret(_ context.Context, id caller.ID, n int) error {
	defer f.lock()()
	if _, ok := f.state.secrets[id][n]; !ok {
		return notFoundf("no secret %d for %s", n, id)
	}
	delete(f.state.secrets[id], n)
	return nil
}

func (f *fakeConfig) ListOverrides(context.Context) ([]storage.CatalogOverride, error) {
	defer f.lock()()
	var out []storage.CatalogOverride
	for _, key := range slices.Sorted(maps.Keys(f.state.overrides)) {
		out = append(out, f.state.overrides[key])
	}
	return out, nil
}

func (f *fakeConfig) CatalogOverrides(ctx context.Context) (catalog.Overrides, error) {
	rows, _ := f.ListOverrides(ctx)
	out := catalog.Overrides{}
	for _, r := range rows {
		out[r.Key] = r.Patch
	}
	return out, nil
}

func (f *fakeConfig) PutOverride(_ context.Context, key string, patch catalog.Override, note, by string) error {
	defer f.lock()()
	f.state.overrides[key] = storage.CatalogOverride{Key: key, Patch: patch, Note: note, UpdatedBy: by}
	return nil
}

func (f *fakeConfig) DeleteOverride(_ context.Context, key string) error {
	defer f.lock()()
	if _, ok := f.state.overrides[key]; !ok {
		return notFoundf("no override %s", key)
	}
	delete(f.state.overrides, key)
	return nil
}

func (f *fakeConfig) UpstreamModels(context.Context) (map[string][]catalog.Explicit, error) {
	defer f.lock()()
	out := map[string][]catalog.Explicit{}
	for _, k := range slices.SortedFunc(maps.Keys(f.state.models), func(a, b modelKey) int {
		return strings.Compare(a.upstream+" "+string(a.model), b.upstream+" "+string(b.model))
	}) {
		out[k.upstream] = append(out[k.upstream], f.state.models[k])
	}
	return out, nil
}

func (f *fakeConfig) PutUpstreamModel(_ context.Context, up string, e catalog.Explicit, _ string) error {
	defer f.lock()()
	f.state.models[modelKey{up, e.Model}] = e
	return nil
}

func (f *fakeConfig) DeleteUpstreamModel(_ context.Context, up string, model catalog.ModelID) error {
	defer f.lock()()
	if _, ok := f.state.models[modelKey{up, model}]; !ok {
		return notFoundf("no model %s on %s", model, up)
	}
	delete(f.state.models, modelKey{up, model})
	return nil
}

// seeInline is a product sending an inline policy.
func (f *fakeConfig) seeInline(hash, caller string, body []byte) {
	defer f.lock()()
	p, err := policy.Parse(body)
	if err != nil {
		panic(err)
	}
	f.state.inline[hash] = storage.InlinePolicy{Hash: hash, Caller: caller, Label: p.Name, Body: body}
}

func (f *fakeConfig) ListInline(context.Context) ([]storage.InlinePolicy, error) {
	defer f.lock()()
	return slices.Collect(maps.Values(f.state.inline)), nil
}

func (f *fakeConfig) Inline(_ context.Context, hash string) (storage.InlinePolicy, error) {
	defer f.lock()()
	p, ok := f.state.inline[hash]
	if !ok {
		return p, notFoundf("no inline policy %s", hash)
	}
	return p, nil
}
