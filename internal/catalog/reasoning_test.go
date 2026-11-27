package catalog

import (
	"slices"
	"testing"
)

func TestReasoningEfforts(t *testing.T) {
	zero, five := 0, 1024
	cases := map[string]struct {
		model RawModel
		want  []string
	}{
		"not a reasoning model": {RawModel{}, nil},
		"effort list, max dropped": {
			RawModel{Reasoning: true, ReasoningOptions: []RawReasoningOption{{Type: "effort", Values: []string{"low", "medium", "high", "xhigh", "max"}}}},
			[]string{"low", "medium", "high", "xhigh"},
		},
		"none means off is allowed": {
			RawModel{Reasoning: true, ReasoningOptions: []RawReasoningOption{{Type: "effort", Values: []string{"none", "minimal", "high"}}}},
			[]string{"off", "minimal", "high"},
		},
		"toggle only gets the default ladder plus off": {
			RawModel{Reasoning: true, ReasoningOptions: []RawReasoningOption{{Type: "toggle"}}},
			[]string{"off", "low", "medium", "high"},
		},
		"budget from zero allows off": {
			RawModel{Reasoning: true, ReasoningOptions: []RawReasoningOption{{Type: "budget_tokens", Min: &zero}}},
			[]string{"off", "low", "medium", "high"},
		},
		"mandatory reasoning never offers off": {
			RawModel{Reasoning: true, ReasoningOptions: []RawReasoningOption{{Type: "budget_tokens", Min: &five}}},
			[]string{"low", "medium", "high"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := reasoningEfforts(tc.model); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
