package server

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/route"
)

// models serves GET /v1/models: what the caller's policy offers its
// tenant. POST carries an inline policy's body, for when helm doesn't know
// its hash yet (409 on GET, as on the model endpoints).
func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	call := callFromHeaders(r)
	if r.Method == http.MethodPost {
		var body struct {
			Policy jsontext.Value `json:"policy"`
		}
		if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1<<20), &body, json.RejectUnknownMembers(true)); err != nil {
			writeError(w, r, http.StatusBadRequest, string(route.ClassInvalidRequest), err.Error())
			return
		}
		call.PolicyBody = body.Policy
	}
	listings, err := s.deps.Router.Menu(call)
	if err != nil {
		writeCallError(w, r, err)
		return
	}
	out := modelList{Data: make([]modelEntry, 0, len(listings))}
	for _, l := range listings {
		out.Data = append(out.Data, entryFor(l))
	}
	writeJSON(w, http.StatusOK, out)
}

// modelList is /v1/models' body. No endpoint, upstream or provider
// appears in it: products never see who serves a model.
type modelList struct {
	Data []modelEntry `json:"data"`
}

type modelEntry struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Vendor         string         `json:"vendor"`
	Kind           catalog.Kind   `json:"kind"`
	Caps           modelCaps      `json:"caps"`
	Limits         modelLimits    `json:"limits"`
	ReferencePrice referencePrice `json:"referencePrice"`
	ReleaseDate    string         `json:"releaseDate,omitempty"`
	Available      bool           `json:"available"`
}

type modelCaps struct {
	Tools            bool     `json:"tools"`
	Images           bool     `json:"images"`
	PDF              bool     `json:"pdf"`
	Audio            bool     `json:"audio"`
	JSON             bool     `json:"json"`
	ReasoningEfforts []string `json:"reasoningEfforts"`
}

type modelLimits struct {
	Context int `json:"context,omitzero"`
	Output  int `json:"output,omitzero"`
}

// referencePrice is what helm pays, in US dollars per million tokens —
// a reference for products setting their own prices, never a bill.
type referencePrice struct {
	InputPerMTok      float64 `json:"inputPerMTok"`
	OutputPerMTok     float64 `json:"outputPerMTok"`
	CacheReadPerMTok  float64 `json:"cacheReadPerMTok,omitzero"`
	CacheWritePerMTok float64 `json:"cacheWritePerMTok,omitzero"`
}

func entryFor(l route.Listing) modelEntry {
	vendor, _, _ := strings.Cut(string(l.Model), "/")
	caps := l.Caps
	return modelEntry{
		ID:     string(l.Model),
		Name:   l.Name,
		Vendor: vendor,
		Kind:   l.Kind,
		Caps: modelCaps{
			Tools:            caps.Tools,
			Images:           slices.Contains(caps.Input, "image"),
			PDF:              slices.Contains(caps.Input, "pdf"),
			Audio:            slices.Contains(caps.Input, "audio"),
			JSON:             caps.StructuredOutput,
			ReasoningEfforts: caps.ReasoningEfforts, // json/v2 writes nil as []
		},
		Limits: modelLimits{Context: l.Limits.Context, Output: l.Limits.Output},
		ReferencePrice: referencePrice{
			InputPerMTok:      dollars(l.Price.Input),
			OutputPerMTok:     dollars(l.Price.Output),
			CacheReadPerMTok:  dollars(l.Price.CacheRead),
			CacheWritePerMTok: dollars(l.Price.CacheWrite),
		},
		ReleaseDate: l.ReleaseDate,
		Available:   l.Available,
	}
}

func dollars(m catalog.MicroUSD) float64 { return float64(m) / 1_000_000 }
