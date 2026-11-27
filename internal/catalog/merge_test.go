package catalog

import (
	"slices"
	"testing"
)

func TestMergeIsAUnionInLadderOrder(t *testing.T) {
	a := Endpoint{Model: "m", Name: "M", Upstream: "a", Price: Price{Input: 3},
		Caps:   Caps{Input: []string{"text"}, ReasoningEfforts: []string{"high", "low"}},
		Limits: Limits{Context: 100, Output: 10}}
	b := Endpoint{Model: "m", Name: "M", Upstream: "b", Price: Price{Input: 1},
		Caps:   Caps{Tools: true, Input: []string{"text", "image"}, ReasoningEfforts: []string{"off", "medium"}},
		Limits: Limits{Context: 200, Output: 5}}
	o := Merge([]Endpoint{a, b})
	if !o.Caps.Tools || !slices.Equal(o.Caps.Input, []string{"text", "image"}) {
		t.Errorf("caps: %+v", o.Caps)
	}
	if !slices.Equal(o.Caps.ReasoningEfforts, []string{"off", "low", "medium", "high"}) {
		t.Errorf("efforts: %v", o.Caps.ReasoningEfforts)
	}
	if o.Limits != (Limits{Context: 200, Output: 10}) || o.Price.Input != 3 {
		t.Errorf("limits %+v, price %+v", o.Limits, o.Price)
	}
}
