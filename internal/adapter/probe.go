package adapter

import (
	"context"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/upstream"
)

// probeTimeout bounds a key test: a slow upstream shouldn't hang the
// operator's request.
const probeTimeout = 20 * time.Second

// ProbeKey makes one tiny call to upstreamModel on up with key — a fresh
// provider, never the cached one, so a bad candidate can't replace a
// working key in use.
func ProbeKey(ctx context.Context, up upstream.Upstream, upstreamModel, key string) error {
	format, ok := formats[up.Adapter]
	if !ok {
		return fmt.Errorf("no adapter %q", up.Adapter)
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	one := int64(1)
	_, err := format.build(up, key).LanguageModel(upstreamModel).DoGenerate(ctx, provider.CallOptions{
		Prompt:          provider.Prompt{provider.UserMessage{Content: []provider.UserPart{provider.TextPart{Text: "hi"}}}},
		MaxOutputTokens: &one,
	})
	return err
}
