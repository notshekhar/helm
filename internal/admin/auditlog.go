package admin

import (
	"time"

	"github.com/notshekhar/helm/internal/audit"
)

// The Audit page: the log, filtered by person, action, target and time.

func listAudit(c *call) (any, error) {
	q := c.r.URL.Query()
	f := audit.Filter{OperatorID: q.Get("operator"), Action: q.Get("action"), Target: q.Get("target")}
	if since := q.Get("since"); since != "" {
		t, err := time.Parse(time.RFC3339, since)
		if err != nil {
			return nil, badRequest("since must be RFC 3339")
		}
		f.Since = t
	}
	entries, err := c.deps.Audit.ListAudit(c.ctx, f)
	if entries == nil {
		entries = []audit.Entry{}
	}
	return entries, err
}
