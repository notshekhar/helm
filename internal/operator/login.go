package operator

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Login checks email and password, plus a TOTP or recovery code when the
// account has 2FA on, and starts a session. Five failures in ten minutes
// lock the account for fifteen — even the right password is refused then.
func (s *Service) Login(ctx context.Context, email, password, code string, meta Meta) (Login, error) {
	acct, err := s.store.AccountByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		// Same work as a real check, so timing doesn't reveal the email.
		CheckPassword(dummyHash, password)
		return Login{}, ErrBadCredentials
	}
	if err != nil {
		return Login{}, err
	}
	if s.now().Before(acct.LockedUntil) {
		return Login{}, ErrLocked
	}
	if !acct.Active {
		return Login{}, s.recordFailure(ctx, acct)
	}
	if err := s.checkFactors(ctx, &acct, password, code); errors.Is(err, ErrCodeRequired) {
		return Login{}, err // not a failure: the form asks for the code next
	} else if err != nil {
		return Login{}, s.recordFailure(ctx, acct)
	}
	acct.FailedLogins, acct.LastActiveAt = 0, s.now()
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return Login{}, err
	}
	return s.startSession(ctx, acct, meta)
}

// dummyHash is checked against when the email is unknown.
var dummyHash, _ = HashPassword("not a real password, only for timing")

// checkFactors verifies the password and, with 2FA on, the code,
// consuming the TOTP step or the recovery code it accepted.
func (s *Service) checkFactors(ctx context.Context, acct *Account, password, code string) error {
	if ok, err := CheckPassword(acct.PasswordHash, password); err != nil || !ok {
		return ErrBadCredentials
	}
	if !acct.TOTPConfirmed {
		return nil
	}
	if strings.TrimSpace(code) == "" {
		return ErrCodeRequired
	}
	if !s.secondFactor(ctx, acct, code) {
		return ErrBadCredentials
	}
	return nil
}

// secondFactor checks a TOTP or recovery code; never true without 2FA on.
func (s *Service) secondFactor(ctx context.Context, acct *Account, code string) bool {
	if !acct.TOTPConfirmed {
		return false
	}
	code = strings.TrimSpace(code)
	if len(code) == totpDigits {
		step, ok := checkTOTP(acct.TOTPSecret, code, s.now(), acct.TOTPLastStep)
		if ok {
			acct.TOTPLastStep = step
		}
		return ok
	}
	used, err := s.store.UseRecoveryCode(ctx, acct.ID, hashSecret(normalizeRecovery(code)))
	return err == nil && used
}

func (s *Service) recordFailure(ctx context.Context, acct Account) error {
	now := s.now()
	if now.Sub(acct.FailedSince) > lockoutWindow {
		acct.FailedLogins, acct.FailedSince = 0, now
	}
	acct.FailedLogins++
	if acct.FailedLogins >= lockoutAttempts {
		acct.LockedUntil, acct.FailedLogins = now.Add(lockoutFor), 0
	}
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return err
	}
	return ErrBadCredentials
}

// startSession signs acct in. A fresh login counts as a step-up.
func (s *Service) startSession(ctx context.Context, acct Account, meta Meta) (Login, error) {
	secret, now := newSecret(), s.now()
	sess := Session{ID: newID(), SecretHash: hashSecret(secret), AccountID: acct.ID, CSRF: newSecret(),
		IP: meta.IP, UserAgent: meta.UserAgent, CreatedAt: now, LastSeenAt: now, SteppedUpAt: now}
	if err := s.store.PutSession(ctx, sess); err != nil {
		return Login{}, err
	}
	return Login{Principal: principalOf(acct, sess, now), SessionSecret: secret}, nil
}

func principalOf(acct Account, sess Session, now time.Time) Principal {
	return Principal{AccountID: acct.ID, Email: acct.Email, Role: acct.Role, SessionID: sess.ID, CSRF: sess.CSRF,
		SteppedUp: now.Sub(sess.SteppedUpAt) <= StepUpWindow, TwoFactor: acct.TOTPConfirmed}
}

// Session finds the signed-in person behind a session cookie, ending
// sessions past their idle or absolute limit.
func (s *Service) Session(ctx context.Context, secret string) (Principal, error) {
	sess, err := s.store.SessionByHash(ctx, hashSecret(secret))
	if err != nil || sess.Revoked {
		return Principal{}, ErrUnauthorized
	}
	now := s.now()
	if now.Sub(sess.LastSeenAt) > SessionIdle || now.Sub(sess.CreatedAt) > SessionAbsolute {
		return Principal{}, ErrUnauthorized
	}
	acct, err := s.activeAccount(ctx, sess.AccountID)
	if err != nil {
		return Principal{}, err
	}
	sess.LastSeenAt = now
	if err := s.store.UpdateSession(ctx, sess); err != nil {
		return Principal{}, err
	}
	return principalOf(acct, sess, now), nil
}

// Token finds the person behind a personal access token. It acts with
// the lower of its own role and the account's current one.
func (s *Service) Token(ctx context.Context, secret string) (Principal, error) {
	if !strings.HasPrefix(secret, TokenPrefix) {
		return Principal{}, ErrUnauthorized
	}
	tok, err := s.store.TokenByHash(ctx, hashSecret(secret))
	if err != nil || tok.Revoked || !s.now().Before(tok.ExpiresAt) {
		return Principal{}, ErrUnauthorized
	}
	acct, err := s.activeAccount(ctx, tok.AccountID)
	if err != nil {
		return Principal{}, err
	}
	tok.LastUsedAt = s.now()
	if err := s.store.UpdateToken(ctx, tok); err != nil {
		return Principal{}, err
	}
	return Principal{AccountID: acct.ID, Email: acct.Email, Role: Lower(tok.Role, acct.Role), TokenID: tok.ID,
		SteppedUp: tok.StepUp, TwoFactor: acct.TOTPConfirmed}, nil
}

func (s *Service) activeAccount(ctx context.Context, id string) (Account, error) {
	acct, err := s.store.Account(ctx, id)
	if err != nil || !acct.Active {
		return Account{}, ErrUnauthorized
	}
	return acct, nil
}

// StepUp confirms a dangerous action inside a session with the password,
// or a fresh code when 2FA is on; it holds for StepUpWindow.
func (s *Service) StepUp(ctx context.Context, p Principal, password, code string) error {
	if p.SessionID == "" {
		return ErrForbidden // a token can't step up; it's made with the flag or not
	}
	acct, err := s.activeAccount(ctx, p.AccountID)
	if err != nil {
		return err
	}
	ok := false
	if password != "" {
		ok, _ = CheckPassword(acct.PasswordHash, password)
	} else {
		ok = s.secondFactor(ctx, &acct, code)
	}
	if !ok {
		return s.recordFailure(ctx, acct)
	}
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return err
	}
	return s.touchStepUp(ctx, p.SessionID, acct.ID)
}

func (s *Service) touchStepUp(ctx context.Context, sessionID, accountID string) error {
	sessions, err := s.store.ListSessions(ctx, accountID)
	if err != nil {
		return err
	}
	for _, sess := range sessions {
		if sess.ID == sessionID {
			sess.SteppedUpAt = s.now()
			return s.store.UpdateSession(ctx, sess)
		}
	}
	return ErrUnauthorized
}

// Logout ends the current session.
func (s *Service) Logout(ctx context.Context, p Principal) error {
	return s.RevokeSession(ctx, p, p.SessionID)
}
