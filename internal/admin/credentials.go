package admin

import (
	"errors"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/storage"
)

// Provider keys: write-only. Nothing here, or anywhere, returns one.

var errNoKEK = errors.New("helm has no HELM_KEK, so it can't store keys; use env: references")

func listCredentials(c *call) (any, error) {
	all, err := c.deps.Credentials.ListCredentials(c.ctx)
	return orEmpty(all), err
}

func putCredential(c *call) (any, error) {
	if c.deps.Keyring == nil {
		return nil, errNoKEK
	}
	id := c.r.PathValue("id")
	c.target = "upstream:" + id
	if _, ok := c.deps.Snapshots.Current().Upstreams[id]; !ok {
		return nil, badRequest("no upstream %q", id)
	}
	in, err := decode[struct {
		Key        string `json:"key"`
		SaveAnyway bool   `json:"saveAnyway"`
	}](c)
	if err != nil {
		return nil, err
	}
	if len(in.Key) < 8 {
		return nil, badRequest("that doesn't look like a provider key")
	}
	if !in.SaveAnyway {
		if err := c.deps.TestKey(c.ctx, id, in.Key); err != nil {
			return nil, badRequest("the key failed a one-token test call (%v); send saveAnyway to store it regardless", err)
		}
	}
	sealed, err := c.deps.Keyring.Seal([]byte(in.Key), storage.CredentialAAD(id))
	if err != nil {
		return nil, err
	}
	if c.before, err = c.previousKey(id); err != nil {
		return nil, err
	}
	if err := c.deps.Credentials.PutCredential(c.ctx, id, sealed, last4(in.Key), c.p.AccountID); err != nil {
		return nil, err
	}
	if err := c.useStoredKey(id); err != nil {
		return nil, err
	}
	c.after = map[string]string{"key": audit.Mask(in.Key)}
	c.afterCommit = append(c.afterCommit, func() { c.deps.StoredKeys.Set(id, in.Key) })
	return map[string]string{"upstream": id, "last4": last4(in.Key)}, nil
}

// useStoredKey points the upstream at the key just stored: a key set on
// the dashboard is the one it uses, whatever env: name it had before.
func (c *call) useStoredKey(id string) error {
	up, err := c.upstream(id)
	if err != nil || up == nil || up.Credential == "stored:"+id {
		return err
	}
	up.Credential = "stored:" + id
	return c.deps.Upstreams.PutUpstream(c.ctx, *up)
}

func last4(key string) string { return key[len(key)-4:] }

// previousKey is the key being replaced, masked, for the audit entry.
func (c *call) previousKey(id string) (any, error) {
	all, err := c.deps.Credentials.ListCredentials(c.ctx)
	for _, cr := range all {
		if cr.UpstreamID == id {
			return map[string]string{"key": "••••" + cr.Last4}, err
		}
	}
	return nil, err
}
