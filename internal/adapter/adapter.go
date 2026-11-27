// Package adapter turns an upstream and an upstream model id into a pigo
// model. One small builder per wire format; nothing else in helm knows
// which provider library speaks to which upstream.
package adapter

import (
	"fmt"
	"sync"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/upstream"
)

// models is what each pigo provider gives us: a model handle by id.
type models interface {
	LanguageModel(id string) provider.LanguageModel
}

// builder makes the provider for one upstream with its key.
type builder func(up upstream.Upstream, apiKey string) models

// wireFormat is one adapter: how to build it, and the reasoning dialect an
// upstream on it gets when its options name none.
type wireFormat struct {
	build     builder
	reasoning string
}

// formats must list the same names as upstream's knownAdapters.
var formats = map[string]wireFormat{
	"openaicompat":    {newOpenAICompat, "effort"},
	"anthropic":       {newAnthropic, "native"},
	"google":          {newGoogle, "native"},
	"openairesponses": {newOpenAIResponses, "native"},
}

// Factory builds models, keeping one provider per upstream so its
// connections are reused across requests.
type Factory struct {
	creds Credentials

	mu        sync.Mutex
	providers map[string]cached // by upstream id
}

// cached remembers what a provider was built from, so an edited upstream
// or a rotated key gets a fresh one.
type cached struct {
	built  upstream.Upstream
	apiKey string
	models models
}

// New returns a Factory resolving keys through creds.
func New(creds Credentials) *Factory {
	return &Factory{creds: creds, providers: map[string]cached{}}
}

// LanguageModel returns the model upstreamModel on up.
func (f *Factory) LanguageModel(up upstream.Upstream, upstreamModel string) (provider.LanguageModel, error) {
	m, err := f.provider(up)
	if err != nil {
		return nil, err
	}
	return withUpstreamOptions(m.LanguageModel(upstreamModel), up), nil
}

func (f *Factory) provider(up upstream.Upstream) (models, error) {
	format, ok := formats[up.Adapter]
	if !ok {
		return nil, fmt.Errorf("upstream %s: no adapter %q", up.ID, up.Adapter)
	}
	if err := checkDialect(up); err != nil {
		return nil, err
	}
	key, err := f.creds.Resolve(up.Credential)
	if err != nil {
		return nil, fmt.Errorf("upstream %s: %w", up.ID, err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.providers[up.ID]; ok && c.built == up && c.apiKey == key {
		return c.models, nil
	}
	m := format.build(up, key)
	f.providers[up.ID] = cached{built: up, apiKey: key, models: m}
	return m, nil
}

// Ready says why up can't be called — most often a key that isn't set —
// or nil when it can. Such an upstream serves nothing until it's fixed.
func (f *Factory) Ready(up upstream.Upstream) error {
	_, err := f.provider(up)
	return err
}
