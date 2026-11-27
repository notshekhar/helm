package operator

import (
	"errors"
	"time"
)

// Limits from operators.md, named once.
const (
	SessionIdle     = 12 * time.Hour
	SessionAbsolute = 7 * 24 * time.Hour
	StepUpWindow    = 10 * time.Minute
	InviteValidFor  = 48 * time.Hour
	TokenMaxTTL     = 90 * 24 * time.Hour
	StepUpTokenTTL  = 24 * time.Hour // a step-up token is short-lived on purpose

	lockoutAttempts = 5
	lockoutWindow   = 10 * time.Minute
	lockoutFor      = 15 * time.Minute
)

var (
	// ErrBadCredentials covers every login failure alike — wrong email,
	// password or code — so a guesser learns nothing from which.
	ErrBadCredentials = errors.New("wrong email, password or code")
	ErrLocked         = errors.New("too many failed attempts; try again later")
	ErrUnauthorized   = errors.New("not signed in")
	ErrForbidden      = errors.New("your role doesn't allow this")
	ErrStepUpRequired = errors.New("confirm your password or a 2FA code first")
	ErrLastOwner      = errors.New("helm needs at least one active owner")
	ErrOwnRole        = errors.New("nobody can change their own role")
	ErrInviteInvalid  = errors.New("this setup link is used, expired or unknown")
	ErrOwnerExists    = errors.New("an active owner already exists; use reset-owner")
	ErrBadTTL         = errors.New("a token lives at most 90 days (24 hours with step-up)")
	// ErrCodeRequired answers a right password on an account with 2FA on
	// and no code sent: the sign-in form then asks for one.
	ErrCodeRequired    = errors.New("enter the code from your authenticator")
	ErrTwoFactorOn     = errors.New("2FA is already on")
	ErrTwoFactorNotSet = errors.New("start 2FA setup first")
)

// Service is the one place account rules live; /admin handlers and the
// CLI both go through it.
type Service struct {
	store Store
	now   func() time.Time
}

func New(store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}
}

// Principal is who an admin request is from, as authentication found it.
type Principal struct {
	AccountID string
	Email     string
	Role      Role // a token's role is capped by its account's current one
	SessionID string
	TokenID   string
	CSRF      string // sessions only; tokens aren't sent by browsers
	SteppedUp bool
	TwoFactor bool // the account has an authenticator confirmed
}

// Can reports whether p holds permission perm.
func (p Principal) Can(perm Permission) bool { return p.Role.Can(perm) }

// Meta is where a request came from, for sessions and the audit log.
type Meta struct {
	IP        string
	UserAgent string
}

// Login is what a successful sign-in hands back, once.
type Login struct {
	Principal     Principal
	SessionSecret string // the cookie value
}
