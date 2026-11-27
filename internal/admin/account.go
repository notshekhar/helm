package admin

import (
	"net/http"
	"time"

	op "github.com/notshekhar/helm/internal/operator"
)

// Signing in, and what every person does to their own account.

type meBody struct {
	ID          string          `json:"id"`
	Email       string          `json:"email"`
	Role        op.Role         `json:"role"`
	SteppedUp   bool            `json:"steppedUp"`
	Permissions []op.Permission `json:"permissions"`
	TwoFactor   bool            `json:"twoFactor"`
	CSRF        string          `json:"csrf,omitempty"` // the dashboard echoes it in X-Helm-CSRF
}

func meOf(p op.Principal) meBody {
	return meBody{ID: p.AccountID, Email: p.Email, Role: p.Role, SteppedUp: p.SteppedUp, TwoFactor: p.TwoFactor,
		CSRF: p.CSRF, Permissions: p.Role.Permissions()}
}

// setup sets a password from a setup link and signs the person in.
func setup(c *call) (any, error) {
	in, err := decode[struct {
		Invite   string `json:"invite"`
		Password string `json:"password"`
	}](c)
	if err != nil {
		return nil, err
	}
	login, err := c.deps.Operators.Setup(c.ctx, in.Invite, in.Password, c.meta)
	if err != nil {
		return nil, err
	}
	return c.signedIn(login), nil
}

func login(c *call) (any, error) {
	in, err := decode[struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}](c)
	if err != nil {
		return nil, err
	}
	c.target = "operator:" + in.Email
	login, err := c.deps.Operators.Login(c.ctx, in.Email, in.Password, in.Code, c.meta)
	if err != nil {
		return nil, err
	}
	return c.signedIn(login), nil
}

// signedIn sets the session cookie and names who signed in for the audit log.
func (c *call) signedIn(login op.Login) meBody {
	c.p = login.Principal
	http.SetCookie(c.w, &http.Cookie{Name: sessionCookie, Value: login.SessionSecret, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: int(op.SessionAbsolute.Seconds())})
	return meOf(login.Principal)
}

func me(c *call) (any, error) { return meOf(c.p), nil }

func logout(c *call) (any, error) {
	if c.p.SessionID == "" {
		return nil, badRequest("a token has no session to end; revoke the token instead")
	}
	http.SetCookie(c.w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	return map[string]bool{"ok": true}, c.deps.Operators.Logout(c.ctx, c.p)
}

func stepUp(c *call) (any, error) {
	in, err := decode[struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}](c)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"steppedUp": true}, c.deps.Operators.StepUp(c.ctx, c.p, in.Password, in.Code)
}

func changePassword(c *call) (any, error) {
	in, err := decode[struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}](c)
	if err != nil {
		return nil, err
	}
	c.target = "operator:" + c.p.AccountID
	return map[string]bool{"ok": true}, c.deps.Operators.ChangePassword(c.ctx, c.p, in.Current, in.Next)
}

type sessionBody struct {
	ID         string    `json:"id"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"userAgent"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Current    bool      `json:"current"`
}

func sessions(c *call) (any, error) {
	all, err := c.deps.Operators.Sessions(c.ctx, c.p)
	out := make([]sessionBody, 0, len(all))
	for _, s := range all {
		out = append(out, sessionBody{ID: s.ID, IP: s.IP, UserAgent: s.UserAgent, CreatedAt: s.CreatedAt,
			LastSeenAt: s.LastSeenAt, Current: s.ID == c.p.SessionID})
	}
	return out, err
}

func revokeSession(c *call) (any, error) {
	c.target = "session:" + c.r.PathValue("id")
	return map[string]bool{"ok": true}, c.deps.Operators.RevokeSession(c.ctx, c.p, c.r.PathValue("id"))
}

type tokenBody struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Role       op.Role   `json:"role"`
	Last4      string    `json:"last4"`
	StepUp     bool      `json:"stepUp"`
	CreatedAt  time.Time `json:"createdAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	Revoked    bool      `json:"revoked"`
	Token      string    `json:"token,omitempty"` // the secret, only in the answer that made it
}

func tokenOf(t op.Token) tokenBody {
	return tokenBody{ID: t.ID, Name: t.Name, Role: t.Role, Last4: t.Last4, StepUp: t.StepUp,
		CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, Revoked: t.Revoked}
}

func tokens(c *call) (any, error) {
	all, err := c.deps.Operators.Tokens(c.ctx, c.p)
	out := make([]tokenBody, 0, len(all))
	for _, t := range all {
		out = append(out, tokenOf(t))
	}
	return out, err
}

func createToken(c *call) (any, error) {
	in, err := decode[struct {
		Name     string  `json:"name"`
		Role     op.Role `json:"role"`
		TTLHours int     `json:"ttlHours"`
		StepUp   bool    `json:"stepUp"`
	}](c)
	if err != nil {
		return nil, err
	}
	secret, tok, err := c.deps.Operators.NewToken(c.ctx, c.p, in.Name, in.Role, time.Duration(in.TTLHours)*time.Hour, in.StepUp)
	if err != nil {
		return nil, err
	}
	c.target, c.after = "token:"+tok.ID, map[string]any{"name": tok.Name, "role": tok.Role, "last4": tok.Last4, "stepUp": tok.StepUp}
	body := tokenOf(tok)
	body.Token = secret
	return body, nil
}

func revokeToken(c *call) (any, error) {
	c.target = "token:" + c.r.PathValue("id")
	return map[string]bool{"ok": true}, c.deps.Operators.RevokeToken(c.ctx, c.p, c.p.AccountID, c.r.PathValue("id"))
}
