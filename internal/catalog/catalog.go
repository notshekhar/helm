// Package catalog knows every model helm can serve and which upstreams
// serve it: public model ids, endpoints, prices we pay, capabilities. It's
// built from models.dev and imports no HTTP-serving or database code.
package catalog

import (
	"maps"
	"slices"
)

// Kind is what a model does. One request uses one kind.
type Kind string

const (
	KindLanguage      Kind = "language"
	KindEmbedding     Kind = "embedding"
	KindRerank        Kind = "rerank"
	KindImage         Kind = "image"
	KindSpeech        Kind = "speech"
	KindTranscription Kind = "transcription"
	KindVideo         Kind = "video"
)

// Endpoint is one public model as served by one upstream.
type Endpoint struct {
	Model         ModelID
	Upstream      string // upstream id: "openrouter"
	UpstreamModel string // the id we send: "anthropic/claude-sonnet-5.5"
	Name          string // display name: "Claude Sonnet 5.5"
	Kind          Kind
	ReleaseDate   string
	Deprecated    bool
	Price         Price
	Limits        Limits
	Caps          Caps
}

// ID names the endpoint in logs, policies and usage: "model@upstream".
func (e Endpoint) ID() string {
	return string(e.Model) + "@" + e.Upstream
}

type Limits struct {
	Context int
	Output  int
}

// Caps are what an endpoint accepts and can do. Routing checks them per
// endpoint, so a request with tools never lands on one without.
type Caps struct {
	Tools            bool
	StructuredOutput bool
	Input            []string // "text", "image", "pdf", "audio", "video"
	Output           []string
	ReasoningEfforts []string // empty: not a reasoning model
}

// Catalog is immutable once built; a refresh builds a new one.
type Catalog struct {
	endpoints map[ModelID][]Endpoint
	legacy    map[string]ModelID // an upstream's own id → public id, where unambiguous
	unmapped  []Unmapped
}

// Unmapped is an upstream listing helm can't serve, and why — shown to an
// operator rather than guessed at.
type Unmapped struct {
	Upstream      string `json:"upstream"`
	UpstreamModel string `json:"upstreamModel"`
	Reason        string `json:"reason"`
}

// Resolve turns what a product sent into a public model id. It accepts
// public ids and, so old chats keep working, the upstream ids oboe stored
// before helm existed ("anthropic/claude-sonnet-4.5").
func (c *Catalog) Resolve(id string) (ModelID, bool) {
	if _, ok := c.endpoints[ModelID(id)]; ok {
		return ModelID(id), true
	}
	m, ok := c.legacy[id]
	return m, ok
}

// Endpoints lists who serves a model, in the order upstreams were given.
func (c *Catalog) Endpoints(m ModelID) []Endpoint {
	return c.endpoints[m]
}

// Models lists every public model, sorted.
func (c *Catalog) Models() []ModelID {
	return slices.Sorted(maps.Keys(c.endpoints))
}

// EndpointCount is the total number of endpoints; a refresh that would
// lose too many of them is refused.
func (c *Catalog) EndpointCount() int {
	n := 0
	for _, eps := range c.endpoints {
		n += len(eps)
	}
	return n
}

// Unmapped lists listings that were skipped for a reason worth a look.
func (c *Catalog) Unmapped() []Unmapped {
	return c.unmapped
}
