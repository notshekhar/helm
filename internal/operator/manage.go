package operator

import "context"

// What admins and owners may do to other people.

// Accounts lists everyone, active or not.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	return s.store.ListAccounts(ctx)
}

// SetRole changes someone else's role. The actor must be able to grant
// both the role they have and the one they'd get — so an admin moves
// people only between viewer and operator — and helm keeps an owner.
func (s *Service) SetRole(ctx context.Context, actor Principal, accountID string, role Role) error {
	if accountID == actor.AccountID {
		return ErrOwnRole
	}
	acct, err := s.store.Account(ctx, accountID)
	if err != nil {
		return err
	}
	if !actor.Can(OperatorsInvite) || !actor.Role.CanGrant(role) || !actor.Role.CanGrant(acct.Role) {
		return ErrForbidden
	}
	if err := s.keepAnOwner(ctx, acct, role, acct.Active); err != nil {
		return err
	}
	acct.Role = role
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return err
	}
	return s.store.RevokeSessions(ctx, acct.ID)
}

// Deactivate ends someone's access for good: sessions and tokens die,
// their audit history stays.
func (s *Service) Deactivate(ctx context.Context, actor Principal, accountID string) error {
	if !actor.Can(OperatorsManage) {
		return ErrForbidden
	}
	acct, err := s.store.Account(ctx, accountID)
	if err != nil {
		return err
	}
	if err := s.keepAnOwner(ctx, acct, acct.Role, false); err != nil {
		return err
	}
	acct.Active = false
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return err
	}
	if err := s.store.RevokeTokens(ctx, acct.ID); err != nil {
		return err
	}
	return s.store.RevokeSessions(ctx, acct.ID)
}

// Reset2FA signs someone out and returns a setup link for a new password,
// for a person who lost their authenticator or password. Their 2FA and
// old password stop working at once; the link turns 2FA off.
func (s *Service) Reset2FA(ctx context.Context, actor Principal, accountID string) (string, error) {
	if !actor.Can(OperatorsManage) {
		return "", ErrForbidden
	}
	acct, err := s.store.Account(ctx, accountID)
	if err != nil {
		return "", err
	}
	acct.PasswordHash = "" // matches no password until the link sets one
	clearTwoFactor(&acct)
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return "", err
	}
	if err := s.store.SetRecoveryCodes(ctx, acct.ID, nil); err != nil {
		return "", err
	}
	if err := s.store.RevokeSessions(ctx, acct.ID); err != nil {
		return "", err
	}
	return s.putInvite(ctx, acct.Email, acct.Role, actor.AccountID)
}

// keepAnOwner refuses a change that would leave no active owner.
func (s *Service) keepAnOwner(ctx context.Context, acct Account, role Role, active bool) error {
	if acct.Role != Owner || !acct.Active || (role == Owner && active) {
		return nil
	}
	owners, err := s.activeOwners(ctx)
	if err != nil {
		return err
	}
	if owners <= 1 {
		return ErrLastOwner
	}
	return nil
}

func (s *Service) activeOwners(ctx context.Context) (int, error) {
	all, err := s.store.ListAccounts(ctx)
	n := 0
	for _, a := range all {
		if a.Active && a.Role == Owner {
			n++
		}
	}
	return n, err
}
