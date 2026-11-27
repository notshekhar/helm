package adapter

import (
	"context"
	"fmt"
	"maps"

	"github.com/notshekhar/helm/internal/ai/middleware"
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/upstream"
)

// reasoningDialect rewrites one call's options so helm's single effort knob
// reaches the upstream the way it understands. Ported from oboe's
// thinking.util (buildThinkingProviderOptions).
type reasoningDialect func(opts provider.CallOptions, optionsKey string) provider.CallOptions

var dialects = map[string]reasoningDialect{
	"effort":     effortDialect,
	"native":     nativeReasoning,
	"openrouter": openRouterDialect,
	"none":       noReasoning,
}

// threeLevels collapses helm's six efforts onto the low|medium|high
// OpenRouter and groq accept.
var threeLevels = map[provider.ReasoningEffort]provider.ReasoningEffort{
	provider.ReasoningMinimal: provider.ReasoningLow,
	provider.ReasoningLow:     provider.ReasoningLow,
	provider.ReasoningMedium:  provider.ReasoningMedium,
	provider.ReasoningHigh:    provider.ReasoningHigh,
	provider.ReasoningXHigh:   provider.ReasoningHigh,
}

// effortDialect sends reasoning_effort low|medium|high. There's no
// portable "off", so off sends nothing.
func effortDialect(opts provider.CallOptions, _ string) provider.CallOptions {
	if level, ok := threeLevels[opts.Reasoning]; ok {
		opts.Reasoning = level
	} else {
		opts.Reasoning = provider.ReasoningDefault
	}
	return opts
}

// openRouterDialect sends OpenRouter's reasoning object, which can also
// turn reasoning off.
func openRouterDialect(opts provider.CallOptions, key string) provider.CallOptions {
	var reasoning map[string]any
	switch level, ok := threeLevels[opts.Reasoning]; {
	case opts.Reasoning == provider.ReasoningNone:
		reasoning = map[string]any{"enabled": false}
	case ok:
		reasoning = map[string]any{"effort": string(level)}
	}
	opts.Reasoning = provider.ReasoningDefault
	if reasoning != nil {
		opts.ProviderOptions = withDefault(opts.ProviderOptions, key, "reasoning", reasoning)
	}
	return opts
}

// nativeReasoning passes helm's effort through: pigo's anthropic, google
// and responses providers map all six levels to their own thinking
// settings.
func nativeReasoning(opts provider.CallOptions, _ string) provider.CallOptions {
	return opts
}

// noReasoning sends nothing: the upstream decides.
func noReasoning(opts provider.CallOptions, _ string) provider.CallOptions {
	opts.Reasoning = provider.ReasoningDefault
	return opts
}

// withDefault sets options[key][field] unless the caller already set it:
// a caller's own providerOptions win over helm's mapping.
func withDefault(options provider.ProviderOptions, key, field string, value any) provider.ProviderOptions {
	out := maps.Clone(options)
	if out == nil {
		out = provider.ProviderOptions{}
	}
	block := maps.Clone(out[key])
	if block == nil {
		block = provider.JSONObject{}
	}
	if _, set := block[field]; !set {
		block[field] = value
	}
	out[key] = block
	return out
}

// withUpstreamOptions wraps m so every call gets up's options: its
// reasoning dialect, and a request to report cost where it's on.
func withUpstreamOptions(m provider.LanguageModel, up upstream.Upstream) provider.LanguageModel {
	dialect := dialects[dialectOf(up)]
	return middleware.Wrap(m, middleware.Middleware{
		Name: "upstream-options:" + up.ID,
		TransformOptions: func(_ context.Context, _ middleware.Info, opts provider.CallOptions) (provider.CallOptions, error) {
			opts = dialect(opts, up.ID)
			if up.Options.ReportCost {
				opts.ProviderOptions = withDefault(opts.ProviderOptions, up.ID, "usage", map[string]any{"include": true})
			}
			return opts, nil
		},
	})
}

// dialectOf is the upstream's reasoning option, or its adapter's default.
func dialectOf(up upstream.Upstream) string {
	if up.Options.Reasoning != "" {
		return up.Options.Reasoning
	}
	return formats[up.Adapter].reasoning
}

func checkDialect(up upstream.Upstream) error {
	if _, ok := dialects[dialectOf(up)]; !ok {
		return fmt.Errorf("upstream %s: unknown reasoning option %q", up.ID, up.Options.Reasoning)
	}
	return nil
}
