package operator

import (
	"context"
	"time"
)

// What every person may do to their own account.

// ChangePassword needs the current password and ends every session,
// this one included: the person signs in again with the new one.
func (s *Service) ChangePassword(ctx context.Context, p Principal, current, next string) error {
	acct, err := s.activeAccount(ctx, p.AccountID)
	if err != nil {
		return err
	}
	if ok, _ := CheckPassword(acct.PasswordHash, current); !ok {
		return s.recordFailure(ctx, acct)
	}
	if acct.PasswordHash, err = HashPassword(next); err != nil {
		return err
	}
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return err
	}
	return s.store.RevokeSessions(ctx, acct.ID)
}

// NewToken makes a personal access token, shown once. Its role is at
// most the person's own; only owners may make step-up tokens, which live
// at most a day.
func (s *Service) NewToken(ctx context.Context, p Principal, name string, role Role, ttl time.Duration, stepUp bool) (string, Token, error) {
	if !role.Valid() || !p.Role.AtLeast(role) || (stepUp && p.Role != Owner) {
		return "", Token{}, ErrForbidden
	}
	limit := TokenMaxTTL
	if stepUp {
		limit = StepUpTokenTTL
	}
	if ttl <= 0 || ttl > limit {
		return "", Token{}, ErrBadTTL
	}
	secret := TokenPrefix + newSecret()
	tok := Token{ID: newID(), SecretHash: hashSecret(secret), AccountID: p.AccountID, Name: name,
		Last4: secret[len(secret)-4:], Role: role, StepUp: stepUp, CreatedAt: s.now(), ExpiresAt: s.now().Add(ttl)}
	return secret, tok, s.store.PutToken(ctx, tok)
}

// Tokens lists a person's tokens (no secrets: they were shown once).
func (s *Service) Tokens(ctx context.Context, p Principal) ([]Token, error) {
	return s.store.ListTokens(ctx, p.AccountID)
}

// RevokeToken ends one of the person's own tokens; owners may end anyone's.
func (s *Service) RevokeToken(ctx context.Context, p Principal, accountID, tokenID string) error {
	if accountID != p.AccountID && !p.Can(OperatorsManage) {
		return ErrForbidden
	}
	tokens, err := s.store.ListTokens(ctx, accountID)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		if t.ID == tokenID {
			t.Revoked = true
			return s.store.UpdateToken(ctx, t)
		}
	}
	return ErrNotFound
}

// Sessions lists a person's live sessions.
func (s *Service) Sessions(ctx context.Context, p Principal) ([]Session, error) {
	all, err := s.store.ListSessions(ctx, p.AccountID)
	var live []Session
	for _, sess := range all {
		if !sess.Revoked && s.now().Sub(sess.LastSeenAt) <= SessionIdle && s.now().Sub(sess.CreatedAt) <= SessionAbsolute {
			live = append(live, sess)
		}
	}
	return live, err
}

// RevokeSession ends one of the person's own sessions.
func (s *Service) RevokeSession(ctx context.Context, p Principal, sessionID string) error {
	sessions, err := s.store.ListSessions(ctx, p.AccountID)
	if err != nil {
		return err
	}
	for _, sess := range sessions {
		if sess.ID == sessionID {
			sess.Revoked = true
			return s.store.UpdateSession(ctx, sess)
		}
	}
	return ErrNotFound
}
