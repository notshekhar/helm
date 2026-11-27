package catalog

import (
	"errors"
	"fmt"
	"strings"
)

// Overrides fix models.dev by key (docs/helm/catalog.md#overrides):
//
//	"vendor:google"             every model of a vendor
//	"model:google/gemini-2.5"   one public model, on every upstream
//	"endpoint:google/gemini-2.5@openrouter"
//
// Keys name the public id models.dev gives, before any publicModel
// remap. Vendor applies first, then model, then endpoint: the narrower
// row wins a field both set.
type Overrides map[string]Override

// Override is one row's patch; a field left unset keeps models.dev's value.
type Override struct {
	PublicModel ModelID      `json:"publicModel,omitzero"` // serve under this id instead
	Hidden      bool         `json:"hidden,omitzero"`      // never serve
	DisplayName string       `json:"displayName,omitzero"`
	Price       *PricePatch  `json:"price,omitzero"`
	Caps        *CapsPatch   `json:"caps,omitzero"`
	Limits      *LimitsPatch `json:"limits,omitzero"`
}

// PricePatch sets prices in micro-dollars per million tokens: prox's 0, or
// a models.dev price that's wrong.
type PricePatch struct {
	Input      *MicroUSD `json:"input,omitzero"`
	Output     *MicroUSD `json:"output,omitzero"`
	CacheRead  *MicroUSD `json:"cacheRead,omitzero"`
	CacheWrite *MicroUSD `json:"cacheWrite,omitzero"`
}

type CapsPatch struct {
	Tools            *bool `json:"tools,omitzero"` // false for an endpoint that rejects tools
	StructuredOutput *bool `json:"structuredOutput,omitzero"`
}

type LimitsPatch struct {
	Context *int `json:"context,omitzero"`
	Output  *int `json:"output,omitzero"`
}

var overrideScopes = []string{"vendor:", "model:", "endpoint:"}

// CheckKey refuses a key no endpoint could ever match.
func CheckKey(key string) error {
	for _, scope := range overrideScopes {
		if rest, ok := strings.CutPrefix(key, scope); ok && rest != "" {
			if scope == "endpoint:" && !strings.Contains(rest, "@") {
				return fmt.Errorf("override %q: an endpoint is model@upstream", key)
			}
			return nil
		}
	}
	return fmt.Errorf("override %q: a key is vendor:…, model:… or endpoint:…", key)
}

// Check refuses overrides with a key that can't match.
func (o Overrides) Check() error {
	var errs []error
	for key := range o {
		errs = append(errs, CheckKey(key))
	}
	return errors.Join(errs...)
}

// apply patches ep with every override that names it; false means an
// override hides it.
func (o Overrides) apply(ep Endpoint) (Endpoint, bool) {
	vendor, _, _ := strings.Cut(string(ep.Model), "/")
	keys := []string{"vendor:" + vendor, "model:" + string(ep.Model), "endpoint:" + ep.ID()}
	for _, key := range keys {
		if ov, ok := o[key]; ok {
			if ov.Hidden {
				return ep, false
			}
			ep = ov.patch(ep)
		}
	}
	return ep, true
}

func (ov Override) patch(ep Endpoint) Endpoint {
	if ov.PublicModel != "" {
		ep.Model = ov.PublicModel
	}
	if ov.DisplayName != "" {
		ep.Name = ov.DisplayName
	}
	if p := ov.Price; p != nil {
		setIf(&ep.Price.Input, p.Input)
		setIf(&ep.Price.Output, p.Output)
		setIf(&ep.Price.CacheRead, p.CacheRead)
		setIf(&ep.Price.CacheWrite, p.CacheWrite)
	}
	if c := ov.Caps; c != nil {
		setIf(&ep.Caps.Tools, c.Tools)
		setIf(&ep.Caps.StructuredOutput, c.StructuredOutput)
	}
	if l := ov.Limits; l != nil {
		setIf(&ep.Limits.Context, l.Context)
		setIf(&ep.Limits.Output, l.Output)
	}
	return ep
}

func setIf[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}
