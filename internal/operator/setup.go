package operator

import (
	"context"
	"errors"
	"strings"
)

// BootstrapOwner makes the setup link for the first owner (`helm admin
// create-owner`). With force, it's `reset-owner`: allowed when owners
// exist, for when every one of them is locked out.
func (s *Service) BootstrapOwner(ctx context.Context, email string, force bool) (string, error) {
	if !force {
		owners, err := s.activeOwners(ctx)
		if err != nil {
			return "", err
		}
		if owners > 0 {
			return "", ErrOwnerExists
		}
	}
	return s.putInvite(ctx, email, Owner, "")
}

// Invite makes a setup link for a new person. Admins invite viewers and
// operators; owners anyone.
func (s *Service) Invite(ctx context.Context, actor Principal, email string, role Role) (string, error) {
	if !actor.Can(OperatorsInvite) || !actor.Role.CanGrant(role) {
		return "", ErrForbidden
	}
	if _, err := s.store.AccountByEmail(ctx, normalizeEmail(email)); err == nil {
		return "", errors.New("that email already has an account")
	}
	return s.putInvite(ctx, email, role, actor.AccountID)
}

func (s *Service) putInvite(ctx context.Context, email string, role Role, by string) (string, error) {
	email = normalizeEmail(email)
	if !strings.Contains(email, "@") {
		return "", errors.New("an email address is required")
	}
	secret := newSecret()
	inv := Invite{SecretHash: hashSecret(secret), Email: email, Role: role, InvitedBy: by,
		ExpiresAt: s.now().Add(InviteValidFor)}
	return secret, s.store.PutInvite(ctx, inv)
}

// Setup sets the password from a setup link, activates the account, uses
// up the link and signs the person in. 2FA is theirs to turn on later
// (BeginTwoFactor). A reset link also clears 2FA: it's how someone who
// lost their authenticator gets back in.
func (s *Service) Setup(ctx context.Context, inviteSecret, password string, meta Meta) (Login, error) {
	inv, err := s.validInvite(ctx, inviteSecret)
	if err != nil {
		return Login{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return Login{}, err
	}
	acct, err := s.setUpAccount(ctx, inv, hash)
	if err != nil {
		return Login{}, err
	}
	if err := s.store.UseInvite(ctx, inv.SecretHash); err != nil {
		return Login{}, err
	}
	return s.startSession(ctx, acct, meta)
}

// setUpAccount makes the invited account, or resets an existing one to
// the new password, the invite's role and no 2FA.
func (s *Service) setUpAccount(ctx context.Context, inv Invite, hash string) (Account, error) {
	acct, err := s.store.AccountByEmail(ctx, inv.Email)
	switch {
	case errors.Is(err, ErrNotFound):
		acct = Account{ID: newID(), Email: inv.Email, Role: inv.Role, CreatedAt: s.now(), PasswordHash: hash, Active: true}
		return acct, s.store.CreateAccount(ctx, acct)
	case err != nil:
		return Account{}, err
	}
	acct.PasswordHash, acct.Role, acct.Active = hash, inv.Role, true
	clearTwoFactor(&acct)
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return Account{}, err
	}
	return acct, s.store.SetRecoveryCodes(ctx, acct.ID, nil)
}

func (s *Service) validInvite(ctx context.Context, secret string) (Invite, error) {
	inv, err := s.store.InviteByHash(ctx, hashSecret(secret))
	if err != nil || inv.Used || s.now().After(inv.ExpiresAt) {
		return Invite{}, ErrInviteInvalid
	}
	return inv, nil
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
