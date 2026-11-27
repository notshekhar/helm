package catalog

import "slices"

// Offer is one model as a product sees it: what the endpoints a policy
// lets it reach can do together. Union, not intersection — a product may
// offer tools if some endpoint has them, and routing keeps tool requests
// on those (docs/helm/catalog.md#capabilities).
type Offer struct {
	Model       ModelID
	Name        string
	Kind        Kind
	ReleaseDate string
	Caps        Caps
	Limits      Limits
	Price       Price // the first endpoint's: the one a plain request tries first
}

// Merge sums up eps, which serve one model and come in policy order.
func Merge(eps []Endpoint) Offer {
	first := eps[0]
	o := Offer{Model: first.Model, Name: first.Name, Kind: first.Kind, ReleaseDate: first.ReleaseDate, Price: first.Price}
	for _, ep := range eps {
		o.Caps.Tools = o.Caps.Tools || ep.Caps.Tools
		o.Caps.StructuredOutput = o.Caps.StructuredOutput || ep.Caps.StructuredOutput
		o.Caps.Input = union(o.Caps.Input, ep.Caps.Input)
		o.Caps.Output = union(o.Caps.Output, ep.Caps.Output)
		o.Caps.ReasoningEfforts = union(o.Caps.ReasoningEfforts, ep.Caps.ReasoningEfforts)
		o.Limits.Context = max(o.Limits.Context, ep.Limits.Context)
		o.Limits.Output = max(o.Limits.Output, ep.Limits.Output)
	}
	slices.SortFunc(o.Caps.ReasoningEfforts, byLadder)
	return o
}

// ladder is every effort a model may list, lowest first.
var ladder = append([]string{"off"}, knownEfforts...)

func byLadder(a, b string) int {
	return slices.Index(ladder, a) - slices.Index(ladder, b)
}

func union(have, more []string) []string {
	for _, s := range more {
		if !slices.Contains(have, s) {
			have = append(have, s)
		}
	}
	return have
}
