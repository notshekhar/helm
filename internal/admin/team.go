package admin

import (
	"time"

	op "github.com/notshekhar/helm/internal/operator"
)

// The Team page: people, their roles, invites, deactivation, 2FA reset.

type operatorBody struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Role         op.Role   `json:"role"`
	Active       bool      `json:"active"`
	TwoFactor    bool      `json:"twoFactor"`
	CreatedAt    time.Time `json:"createdAt"`
	LastActiveAt time.Time `json:"lastActiveAt"`
}

func listOperators(c *call) (any, error) {
	all, err := c.deps.Operators.Accounts(c.ctx)
	out := make([]operatorBody, 0, len(all))
	for _, a := range all {
		out = append(out, operatorBody{ID: a.ID, Email: a.Email, Role: a.Role, Active: a.Active,
			TwoFactor: a.TOTPConfirmed, CreatedAt: a.CreatedAt, LastActiveAt: a.LastActiveAt})
	}
	return out, err
}

func invite(c *call) (any, error) {
	in, err := decode[struct {
		Email string  `json:"email"`
		Role  op.Role `json:"role"`
	}](c)
	if err != nil {
		return nil, err
	}
	link, err := c.deps.Operators.Invite(c.ctx, c.p, in.Email, in.Role)
	if err != nil {
		return nil, err
	}
	c.target, c.after = "operator:"+in.Email, map[string]any{"email": in.Email, "role": in.Role}
	return map[string]any{"invite": link, "expiresInHours": op.InviteValidFor.Hours()}, nil
}

func setRole(c *call) (any, error) {
	in, err := decode[struct {
		Role op.Role `json:"role"`
	}](c)
	if err != nil {
		return nil, err
	}
	id := c.r.PathValue("id")
	before, err := c.account(id)
	if err != nil {
		return nil, err
	}
	if err := c.deps.Operators.SetRole(c.ctx, c.p, id, in.Role); err != nil {
		return nil, err
	}
	c.before, c.after = map[string]any{"role": before.Role}, map[string]any{"role": in.Role}
	return map[string]bool{"ok": true}, nil
}

func deactivate(c *call) (any, error) {
	id := c.r.PathValue("id")
	if _, err := c.account(id); err != nil {
		return nil, err
	}
	c.before, c.after = map[string]bool{"active": true}, map[string]bool{"active": false}
	return map[string]bool{"ok": true}, c.deps.Operators.Deactivate(c.ctx, c.p, id)
}

func reset2FA(c *call) (any, error) {
	id := c.r.PathValue("id")
	if _, err := c.account(id); err != nil {
		return nil, err
	}
	link, err := c.deps.Operators.Reset2FA(c.ctx, c.p, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"invite": link}, nil
}

// account loads a person and names them as the audit target.
func (c *call) account(id string) (op.Account, error) {
	c.target = "operator:" + id
	all, err := c.deps.Operators.Accounts(c.ctx)
	if err != nil {
		return op.Account{}, err
	}
	for _, a := range all {
		if a.ID == id {
			return a, nil
		}
	}
	return op.Account{}, op.ErrNotFound
}
