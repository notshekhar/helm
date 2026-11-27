package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/operator"
)

// Operators is the operator.Store over Postgres. Every method joins the
// transaction its ctx carries (see Atomic).
type Operators struct{ db *DB }

// Operators is the operator.Store over this database.
func (db *DB) Operators() operator.Store { return &Operators{db: db} }

var _ operator.Store = (*Operators)(nil)

const accountColumns = `id, email, role, password_hash, totp_secret, totp_confirmed, totp_last_step, active,
	failed_logins, failed_since, locked_until, created_at, last_active_at`

func scanAccount(row pgx.Row) (operator.Account, error) {
	var a operator.Account
	err := row.Scan(&a.ID, &a.Email, &a.Role, &a.PasswordHash, &a.TOTPSecret, &a.TOTPConfirmed, &a.TOTPLastStep,
		&a.Active, &a.FailedLogins, &a.FailedSince, &a.LockedUntil, &a.CreatedAt, &a.LastActiveAt)
	return a, notFound(err)
}

// notFound turns "no rows" into the operator package's ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return operator.ErrNotFound
	}
	return err
}

func (o *Operators) CreateAccount(ctx context.Context, a operator.Account) error {
	_, err := o.db.q(ctx).Exec(ctx, `insert into operators (`+accountColumns+`)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		a.ID, a.Email, a.Role, a.PasswordHash, a.TOTPSecret, a.TOTPConfirmed, a.TOTPLastStep, a.Active,
		a.FailedLogins, a.FailedSince, a.LockedUntil, a.CreatedAt, a.LastActiveAt)
	return err
}

func (o *Operators) UpdateAccount(ctx context.Context, a operator.Account) error {
	_, err := o.db.q(ctx).Exec(ctx, `update operators set email = $2, role = $3, password_hash = $4,
		totp_secret = $5, totp_confirmed = $6, totp_last_step = $7, active = $8, failed_logins = $9,
		failed_since = $10, locked_until = $11, last_active_at = $12 where id = $1`,
		a.ID, a.Email, a.Role, a.PasswordHash, a.TOTPSecret, a.TOTPConfirmed, a.TOTPLastStep, a.Active,
		a.FailedLogins, a.FailedSince, a.LockedUntil, a.LastActiveAt)
	return err
}

func (o *Operators) Account(ctx context.Context, id string) (operator.Account, error) {
	return scanAccount(o.db.q(ctx).QueryRow(ctx, `select `+accountColumns+` from operators where id = $1`, id))
}

func (o *Operators) AccountByEmail(ctx context.Context, email string) (operator.Account, error) {
	return scanAccount(o.db.q(ctx).QueryRow(ctx, `select `+accountColumns+` from operators where email = $1`, email))
}

func (o *Operators) ListAccounts(ctx context.Context) ([]operator.Account, error) {
	rows, err := o.db.q(ctx).Query(ctx, `select `+accountColumns+` from operators order by created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (operator.Account, error) { return scanAccount(r) })
}

func (o *Operators) SetRecoveryCodes(ctx context.Context, id string, hashes []string) error {
	q := o.db.q(ctx)
	if _, err := q.Exec(ctx, `delete from operator_recovery_codes where operator_id = $1`, id); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `insert into operator_recovery_codes (operator_id, code_hash)
		select $1, unnest($2::text[])`, id, hashes)
	return err
}

func (o *Operators) UseRecoveryCode(ctx context.Context, id, hash string) (bool, error) {
	tag, err := o.db.q(ctx).Exec(ctx, `delete from operator_recovery_codes where operator_id = $1 and code_hash = $2`, id, hash)
	return tag.RowsAffected() == 1, err
}

func (o *Operators) PutInvite(ctx context.Context, inv operator.Invite) error {
	_, err := o.db.q(ctx).Exec(ctx, `insert into operator_invites (secret_hash, email, role, invited_by, expires_at)
		values ($1, $2, $3, nullif($4, ''), $5)`, inv.SecretHash, inv.Email, inv.Role, inv.InvitedBy, inv.ExpiresAt)
	return err
}

func (o *Operators) InviteByHash(ctx context.Context, hash string) (operator.Invite, error) {
	var inv operator.Invite
	err := o.db.q(ctx).QueryRow(ctx, `select secret_hash, email, role, coalesce(invited_by, ''), expires_at, used
		from operator_invites where secret_hash = $1`, hash).
		Scan(&inv.SecretHash, &inv.Email, &inv.Role, &inv.InvitedBy, &inv.ExpiresAt, &inv.Used)
	return inv, notFound(err)
}

func (o *Operators) UseInvite(ctx context.Context, hash string) error {
	_, err := o.db.q(ctx).Exec(ctx, `update operator_invites set used = true where secret_hash = $1`, hash)
	return err
}

const sessionColumns = `id, secret_hash, operator_id, csrf, ip, user_agent, created_at, last_seen_at, stepped_up_at, revoked`

func scanSession(row pgx.Row) (operator.Session, error) {
	var s operator.Session
	err := row.Scan(&s.ID, &s.SecretHash, &s.AccountID, &s.CSRF, &s.IP, &s.UserAgent,
		&s.CreatedAt, &s.LastSeenAt, &s.SteppedUpAt, &s.Revoked)
	return s, notFound(err)
}

func (o *Operators) PutSession(ctx context.Context, s operator.Session) error {
	_, err := o.db.q(ctx).Exec(ctx, `insert into operator_sessions (`+sessionColumns+`)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		s.ID, s.SecretHash, s.AccountID, s.CSRF, s.IP, s.UserAgent, s.CreatedAt, s.LastSeenAt, s.SteppedUpAt, s.Revoked)
	return err
}

func (o *Operators) SessionByHash(ctx context.Context, hash string) (operator.Session, error) {
	return scanSession(o.db.q(ctx).QueryRow(ctx, `select `+sessionColumns+` from operator_sessions where secret_hash = $1`, hash))
}

func (o *Operators) UpdateSession(ctx context.Context, s operator.Session) error {
	_, err := o.db.q(ctx).Exec(ctx, `update operator_sessions set last_seen_at = $2, stepped_up_at = $3, revoked = $4
		where id = $1`, s.ID, s.LastSeenAt, s.SteppedUpAt, s.Revoked)
	return err
}

func (o *Operators) ListSessions(ctx context.Context, accountID string) ([]operator.Session, error) {
	rows, err := o.db.q(ctx).Query(ctx, `select `+sessionColumns+` from operator_sessions
		where operator_id = $1 order by created_at`, accountID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (operator.Session, error) { return scanSession(r) })
}

func (o *Operators) RevokeSessions(ctx context.Context, accountID string) error {
	_, err := o.db.q(ctx).Exec(ctx, `update operator_sessions set revoked = true where operator_id = $1`, accountID)
	return err
}

const tokenColumns = `id, secret_hash, operator_id, name, last4, role, step_up, created_at, expires_at, last_used_at, revoked`

func scanToken(row pgx.Row) (operator.Token, error) {
	var t operator.Token
	err := row.Scan(&t.ID, &t.SecretHash, &t.AccountID, &t.Name, &t.Last4, &t.Role, &t.StepUp,
		&t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.Revoked)
	return t, notFound(err)
}

func (o *Operators) PutToken(ctx context.Context, t operator.Token) error {
	_, err := o.db.q(ctx).Exec(ctx, `insert into operator_tokens (`+tokenColumns+`)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		t.ID, t.SecretHash, t.AccountID, t.Name, t.Last4, t.Role, t.StepUp, t.CreatedAt, t.ExpiresAt, t.LastUsedAt, t.Revoked)
	return err
}

func (o *Operators) TokenByHash(ctx context.Context, hash string) (operator.Token, error) {
	return scanToken(o.db.q(ctx).QueryRow(ctx, `select `+tokenColumns+` from operator_tokens where secret_hash = $1`, hash))
}

func (o *Operators) UpdateToken(ctx context.Context, t operator.Token) error {
	_, err := o.db.q(ctx).Exec(ctx, `update operator_tokens set last_used_at = $2, revoked = $3 where id = $1`,
		t.ID, t.LastUsedAt, t.Revoked)
	return err
}

func (o *Operators) ListTokens(ctx context.Context, accountID string) ([]operator.Token, error) {
	rows, err := o.db.q(ctx).Query(ctx, `select `+tokenColumns+` from operator_tokens
		where operator_id = $1 order by created_at`, accountID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (operator.Token, error) { return scanToken(r) })
}

func (o *Operators) RevokeTokens(ctx context.Context, accountID string) error {
	_, err := o.db.q(ctx).Exec(ctx, `update operator_tokens set revoked = true where operator_id = $1`, accountID)
	return err
}
