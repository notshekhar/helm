package sqlite

import (
	"context"
	"database/sql"

	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/storage"
)

// Operators is the operator.Store over this file. Every method joins the
// transaction its ctx carries.
type Operators struct{ db *DB }

const accountColumns = `id, email, role, password_hash, totp_secret, totp_confirmed, totp_last_step, active,
	failed_logins, failed_since, locked_until, created_at, last_active_at`

// row is what a single-row query and a rows cursor both scan.
type row interface{ Scan(dest ...any) error }

func scanAccount(r row) (a operator.Account, err error) {
	err = r.Scan(&a.ID, &a.Email, &a.Role, &a.PasswordHash, &a.TOTPSecret, &a.TOTPConfirmed, &a.TOTPLastStep,
		&a.Active, &a.FailedLogins, at(&a.FailedSince), at(&a.LockedUntil), at(&a.CreatedAt), at(&a.LastActiveAt))
	return a, notFound(err)
}

func (o *Operators) CreateAccount(ctx context.Context, a operator.Account) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `insert into operators (`+accountColumns+`)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Email, string(a.Role), a.PasswordHash, a.TOTPSecret, a.TOTPConfirmed, a.TOTPLastStep, a.Active,
		a.FailedLogins, stamp(a.FailedSince), stamp(a.LockedUntil), stamp(a.CreatedAt), stamp(a.LastActiveAt))
	return err
}

func (o *Operators) UpdateAccount(ctx context.Context, a operator.Account) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `update operators set email = ?, role = ?, password_hash = ?,
		totp_secret = ?, totp_confirmed = ?, totp_last_step = ?, active = ?, failed_logins = ?,
		failed_since = ?, locked_until = ?, last_active_at = ? where id = ?`,
		a.Email, string(a.Role), a.PasswordHash, a.TOTPSecret, a.TOTPConfirmed, a.TOTPLastStep, a.Active,
		a.FailedLogins, stamp(a.FailedSince), stamp(a.LockedUntil), stamp(a.LastActiveAt), a.ID)
	return err
}

func (o *Operators) Account(ctx context.Context, id string) (operator.Account, error) {
	return scanAccount(o.db.q(ctx).QueryRowContext(ctx, `select `+accountColumns+` from operators where id = ?`, id))
}

func (o *Operators) AccountByEmail(ctx context.Context, email string) (operator.Account, error) {
	return scanAccount(o.db.q(ctx).QueryRowContext(ctx, `select `+accountColumns+` from operators where email = ?`, email))
}

func (o *Operators) ListAccounts(ctx context.Context) ([]operator.Account, error) {
	rows, err := o.db.q(ctx).QueryContext(ctx, `select `+accountColumns+` from operators order by created_at`)
	return collect(rows, err, func(r *sql.Rows) (operator.Account, error) { return scanAccount(r) })
}

func (o *Operators) SetRecoveryCodes(ctx context.Context, id string, hashes []string) error {
	return o.db.Atomic(ctx, func(ctx context.Context) error {
		q := o.db.q(ctx)
		if _, err := q.ExecContext(ctx, `delete from operator_recovery_codes where operator_id = ?`, id); err != nil {
			return err
		}
		for _, h := range hashes {
			if _, err := q.ExecContext(ctx, `insert into operator_recovery_codes (operator_id, code_hash) values (?, ?)`, id, h); err != nil {
				return err
			}
		}
		return nil
	})
}

func (o *Operators) UseRecoveryCode(ctx context.Context, id, hash string) (bool, error) {
	err := affected(o.db.q(ctx).ExecContext(ctx, `delete from operator_recovery_codes where operator_id = ? and code_hash = ?`, id, hash))
	if err == storage.ErrNotFound {
		return false, nil
	}
	return err == nil, err
}

func (o *Operators) PutInvite(ctx context.Context, inv operator.Invite) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `insert into operator_invites (secret_hash, email, role, invited_by, expires_at)
		values (?, ?, ?, ?, ?)`, inv.SecretHash, inv.Email, string(inv.Role), sqlNull(inv.InvitedBy), stamp(inv.ExpiresAt))
	return err
}

func (o *Operators) InviteByHash(ctx context.Context, hash string) (inv operator.Invite, err error) {
	err = o.db.q(ctx).QueryRowContext(ctx, `select secret_hash, email, role, coalesce(invited_by, ''), expires_at, used
		from operator_invites where secret_hash = ?`, hash).
		Scan(&inv.SecretHash, &inv.Email, &inv.Role, &inv.InvitedBy, at(&inv.ExpiresAt), &inv.Used)
	return inv, notFound(err)
}

func (o *Operators) UseInvite(ctx context.Context, hash string) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `update operator_invites set used = 1 where secret_hash = ?`, hash)
	return err
}

const sessionColumns = `id, secret_hash, operator_id, csrf, ip, user_agent, created_at, last_seen_at, stepped_up_at, revoked`

func scanSession(r row) (s operator.Session, err error) {
	err = r.Scan(&s.ID, &s.SecretHash, &s.AccountID, &s.CSRF, &s.IP, &s.UserAgent,
		at(&s.CreatedAt), at(&s.LastSeenAt), at(&s.SteppedUpAt), &s.Revoked)
	return s, notFound(err)
}

func (o *Operators) PutSession(ctx context.Context, s operator.Session) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `insert into operator_sessions (`+sessionColumns+`)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.SecretHash, s.AccountID, s.CSRF, s.IP, s.UserAgent, stamp(s.CreatedAt), stamp(s.LastSeenAt), stamp(s.SteppedUpAt), s.Revoked)
	return err
}

func (o *Operators) SessionByHash(ctx context.Context, hash string) (operator.Session, error) {
	return scanSession(o.db.q(ctx).QueryRowContext(ctx, `select `+sessionColumns+` from operator_sessions where secret_hash = ?`, hash))
}

func (o *Operators) UpdateSession(ctx context.Context, s operator.Session) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `update operator_sessions set last_seen_at = ?, stepped_up_at = ?, revoked = ?
		where id = ?`, stamp(s.LastSeenAt), stamp(s.SteppedUpAt), s.Revoked, s.ID)
	return err
}

func (o *Operators) ListSessions(ctx context.Context, accountID string) ([]operator.Session, error) {
	rows, err := o.db.q(ctx).QueryContext(ctx, `select `+sessionColumns+` from operator_sessions
		where operator_id = ? order by created_at`, accountID)
	return collect(rows, err, func(r *sql.Rows) (operator.Session, error) { return scanSession(r) })
}

func (o *Operators) RevokeSessions(ctx context.Context, accountID string) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `update operator_sessions set revoked = 1 where operator_id = ?`, accountID)
	return err
}

const tokenColumns = `id, secret_hash, operator_id, name, last4, role, step_up, created_at, expires_at, last_used_at, revoked`

func scanToken(r row) (t operator.Token, err error) {
	err = r.Scan(&t.ID, &t.SecretHash, &t.AccountID, &t.Name, &t.Last4, &t.Role, &t.StepUp,
		at(&t.CreatedAt), at(&t.ExpiresAt), at(&t.LastUsedAt), &t.Revoked)
	return t, notFound(err)
}

func (o *Operators) PutToken(ctx context.Context, t operator.Token) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `insert into operator_tokens (`+tokenColumns+`)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.SecretHash, t.AccountID, t.Name, t.Last4, string(t.Role), t.StepUp,
		stamp(t.CreatedAt), stamp(t.ExpiresAt), stamp(t.LastUsedAt), t.Revoked)
	return err
}

func (o *Operators) TokenByHash(ctx context.Context, hash string) (operator.Token, error) {
	return scanToken(o.db.q(ctx).QueryRowContext(ctx, `select `+tokenColumns+` from operator_tokens where secret_hash = ?`, hash))
}

func (o *Operators) UpdateToken(ctx context.Context, t operator.Token) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `update operator_tokens set last_used_at = ?, revoked = ? where id = ?`,
		stamp(t.LastUsedAt), t.Revoked, t.ID)
	return err
}

func (o *Operators) ListTokens(ctx context.Context, accountID string) ([]operator.Token, error) {
	rows, err := o.db.q(ctx).QueryContext(ctx, `select `+tokenColumns+` from operator_tokens
		where operator_id = ? order by created_at`, accountID)
	return collect(rows, err, func(r *sql.Rows) (operator.Token, error) { return scanToken(r) })
}

func (o *Operators) RevokeTokens(ctx context.Context, accountID string) error {
	_, err := o.db.q(ctx).ExecContext(ctx, `update operator_tokens set revoked = 1 where operator_id = ?`, accountID)
	return err
}
