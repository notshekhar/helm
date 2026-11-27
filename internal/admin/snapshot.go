package admin

import "time"

type snapshotBody struct {
	Version   int64     `json:"version"`
	BuiltAt   time.Time `json:"builtAt"`
	Upstreams int       `json:"upstreams"`
	Policies  int       `json:"policies"`
	Callers   int       `json:"callers"`
	Models    int       `json:"models"`
	Endpoints int       `json:"endpoints"`
	// LastError is why the latest rebuild was refused; the version above
	// is still serving.
	LastError string `json:"lastError,omitempty"`
}

func snapshotStatus(c *call) (any, error) {
	s := c.deps.Snapshots.Current()
	body := snapshotBody{Version: s.Version, BuiltAt: s.BuiltAt, Upstreams: len(s.Upstreams), Policies: len(s.Policies),
		Callers: len(s.Ceilings), Models: len(s.Catalog.Models()), Endpoints: s.Catalog.EndpointCount()}
	if err := c.deps.Snapshots.LastError(); err != nil {
		body.LastError = err.Error()
	}
	return body, nil
}
