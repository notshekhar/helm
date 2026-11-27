package operator

import (
	"context"
	"errors"
	"time"
)

// Account is one person. They're deactivated, never deleted, so their
// audit history keeps a name.
type Account struct {
	ID            string
	Email         string
	Role          Role
	PasswordHash  string
	TOTPSecret    string
	TOTPConfirmed bool
	TOTPLastStep  int64 // the last code used; older ones are refused
	Active        bool
	FailedLogins  int
	FailedSince   time.Time
	LockedUntil   time.Time
	CreatedAt     time.Time
	LastActiveAt  time.Time
}

// Session is a signed-in browser. ID is public (to list and revoke);
// only the hash of the cookie's secret is stored.
type Session struct {
	ID          string
	SecretHash  string
	AccountID   string
	CSRF        string
	IP          string
	UserAgent   string
	CreatedAt   time.Time
	LastSeenAt  time.Time
	SteppedUpAt time.Time
	Revoked     bool
}

// Token is a personal access token, `helm_pat_…`.
type Token struct {
	ID         string
	SecretHash string
	AccountID  string
	Name       string
	Last4      string
	Role       Role
	StepUp     bool
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt time.Time
	Revoked    bool
}

// Invite is a one-time setup link: for a new person, and also to redo an
// existing person's password and 2FA (owner reset, 2FA reset).
type Invite struct {
	SecretHash string
	Email      string
	Role       Role
	InvitedBy  string // account id; "" from the CLI
	ExpiresAt  time.Time
	Used       bool
}

var ErrNotFound = errors.New("not found")

// Store keeps accounts and their credentials. Postgres in production
// (internal/store), MemStore in tests.
type Store interface {
	CreateAccount(ctx context.Context, a Account) error
	UpdateAccount(ctx context.Context, a Account) error
	Account(ctx context.Context, id string) (Account, error)
	AccountByEmail(ctx context.Context, email string) (Account, error)
	ListAccounts(ctx context.Context) ([]Account, error)

	SetRecoveryCodes(ctx context.Context, accountID string, hashes []string) error
	// UseRecoveryCode consumes one code; false if it isn't one.
	UseRecoveryCode(ctx context.Context, accountID, hash string) (bool, error)

	PutInvite(ctx context.Context, inv Invite) error
	InviteByHash(ctx context.Context, hash string) (Invite, error)
	UseInvite(ctx context.Context, hash string) error

	PutSession(ctx context.Context, s Session) error
	SessionByHash(ctx context.Context, hash string) (Session, error)
	UpdateSession(ctx context.Context, s Session) error
	ListSessions(ctx context.Context, accountID string) ([]Session, error)
	// RevokeSessions ends every session of an account.
	RevokeSessions(ctx context.Context, accountID string) error

	PutToken(ctx context.Context, t Token) error
	TokenByHash(ctx context.Context, hash string) (Token, error)
	UpdateToken(ctx context.Context, t Token) error
	ListTokens(ctx context.Context, accountID string) ([]Token, error)
	RevokeTokens(ctx context.Context, accountID string) error
}
