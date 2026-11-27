package catalog

import "slices"

// knownEfforts are the reasoning levels helm's adapters know how to send,
// lowest first. Anything else models.dev lists (e.g. "max") is dropped
// until an adapter maps it.
var knownEfforts = []string{"minimal", "low", "medium", "high", "xhigh"}

// defaultEfforts is the ladder for a reasoning model whose models.dev entry
// names no levels (toggle- or budget-only).
var defaultEfforts = []string{"low", "medium", "high"}

// reasoningEfforts is the effort ladder a model supports, from models.dev's
// reasoning_options. "off" is offered only when the model allows turning
// reasoning off: some (gemini-3 preview) mandate it and reject "off".
// Ported from oboe-backend's deriveReasoningEfforts.
func reasoningEfforts(m RawModel) []string {
	if !m.Reasoning {
		return nil
	}
	offAllowed := false
	levels := map[string]bool{}
	for _, o := range m.ReasoningOptions {
		switch o.Type {
		case "toggle":
			offAllowed = true
		case "effort":
			for _, v := range o.Values {
				if v == "none" || v == "off" {
					offAllowed = true
				}
				levels[v] = true
			}
		case "budget_tokens":
			if o.Min == nil || *o.Min <= 0 {
				offAllowed = true
			}
		}
	}

	var ladder []string
	for _, e := range knownEfforts {
		if levels[e] {
			ladder = append(ladder, e)
		}
	}
	if len(ladder) == 0 {
		ladder = slices.Clone(defaultEfforts)
	}
	if offAllowed {
		ladder = append([]string{"off"}, ladder...)
	}
	return ladder
}
