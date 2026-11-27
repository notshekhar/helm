package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Explicit is one model an upstream serves that models.dev doesn't list
// for it — prox, ollama, a custom gateway — kept in upstream_models. What
// it leaves out comes from the same model on another upstream when the
// catalog has one (so a prox row needs only the two ids), else a plain
// text model with tools.
type Explicit struct {
	Model         ModelID      `json:"model"`         // public id: "anthropic/claude-sonnet-5-5"
	UpstreamModel string       `json:"upstreamModel"` // the id sent: "claude-sonnet-5-5"
	Name          string       `json:"name,omitzero"`
	Price         *PricePatch  `json:"price,omitzero"` // ignored on a free upstream
	Caps          *CapsPatch   `json:"caps,omitzero"`
	Limits        *LimitsPatch `json:"limits,omitzero"`
}

// Check refuses a row no request could use.
func (e Explicit) Check() error {
	vendor, name, ok := strings.Cut(string(e.Model), "/")
	if !ok || vendor == "" || name == "" || strings.ToLower(string(e.Model)) != string(e.Model) {
		return fmt.Errorf("model %q: a public id is lower-case vendor/name", e.Model)
	}
	if e.UpstreamModel == "" {
		return fmt.Errorf("model %s: the upstream's id for it is empty", e.Model)
	}
	return nil
}

// CheckExplicit checks every row of every upstream.
func CheckExplicit(rows map[string][]Explicit) error {
	var errs []error
	for up, list := range rows {
		for _, e := range list {
			if err := e.Check(); err != nil {
				errs = append(errs, fmt.Errorf("upstream %s: %w", up, err))
			}
		}
	}
	return errors.Join(errs...)
}

// addExplicit adds src's own rows, replacing a models.dev listing of the
// same model on the same upstream.
func (b *builder) addExplicit(src Source) {
	for _, e := range src.Models {
		ep, known := b.template(e.Model)
		ep.Upstream, ep.UpstreamModel = src.Upstream, e.UpstreamModel
		if e.Name != "" {
			ep.Name = e.Name
		}
		if !known && e.Price == nil && !src.Free {
			b.unmapped(src, e.UpstreamModel, "no price")
			continue
		}
		ep = Override{Price: e.Price, Caps: e.Caps, Limits: e.Limits}.patch(ep)
		b.drop(ep.ID())
		b.serve(src, ep)
	}
}

// template is the model as another upstream serves it, or a bare text
// model when no upstream lists it.
func (b *builder) template(m ModelID) (Endpoint, bool) {
	if eps := b.cat.endpoints[m]; len(eps) > 0 {
		ep := eps[0]
		ep.Caps.Input, ep.Caps.Output = slices.Clone(ep.Caps.Input), slices.Clone(ep.Caps.Output)
		return ep, true
	}
	return Endpoint{
		Model: m, Name: string(m), Kind: KindLanguage,
		Caps: Caps{Tools: true, Input: []string{"text"}, Output: []string{"text"}},
	}, false
}

// drop removes the endpoint with this id, if any.
func (b *builder) drop(id string) {
	for m, eps := range b.cat.endpoints {
		b.cat.endpoints[m] = slices.DeleteFunc(eps, func(ep Endpoint) bool { return ep.ID() == id })
	}
}
