package operator

import "context"

// 2FA is each person's own choice: sign-in takes just the password until
// they turn it on here. Turning it on is two steps, so a mistyped key in
// the authenticator can't lock anyone out: begin makes a secret to scan,
// and only a code that matches it switches 2FA on.

// BeginTwoFactor makes a fresh authenticator secret for p to scan.
func (s *Service) BeginTwoFactor(ctx context.Context, p Principal) (string, error) {
	acct, err := s.activeAccount(ctx, p.AccountID)
	if err != nil {
		return "", err
	}
	if acct.TOTPConfirmed {
		return "", ErrTwoFactorOn
	}
	acct.TOTPSecret, acct.TOTPLastStep = NewTOTPSecret(), 0
	return acct.TOTPSecret, s.store.UpdateAccount(ctx, acct)
}

// ConfirmTwoFactor turns 2FA on with one code from the secret begin made,
// and returns the recovery codes, shown once.
func (s *Service) ConfirmTwoFactor(ctx context.Context, p Principal, code string) ([]string, error) {
	acct, err := s.activeAccount(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	if acct.TOTPConfirmed {
		return nil, ErrTwoFactorOn
	}
	if acct.TOTPSecret == "" {
		return nil, ErrTwoFactorNotSet
	}
	step, ok := checkTOTP(acct.TOTPSecret, code, s.now(), 0)
	if !ok {
		return nil, s.recordFailure(ctx, acct)
	}
	acct.TOTPConfirmed, acct.TOTPLastStep = true, step
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return nil, err
	}
	codes, hashes := newRecoveryCodes()
	return codes, s.store.SetRecoveryCodes(ctx, acct.ID, hashes)
}

// DisableTwoFactor turns p's 2FA off; sign-in takes the password alone.
func (s *Service) DisableTwoFactor(ctx context.Context, p Principal) error {
	acct, err := s.activeAccount(ctx, p.AccountID)
	if err != nil {
		return err
	}
	clearTwoFactor(&acct)
	if err := s.store.UpdateAccount(ctx, acct); err != nil {
		return err
	}
	return s.store.SetRecoveryCodes(ctx, acct.ID, nil)
}

// clearTwoFactor forgets the authenticator. Callers also drop the
// recovery codes, which belong to it.
func clearTwoFactor(acct *Account) {
	acct.TOTPSecret, acct.TOTPConfirmed, acct.TOTPLastStep = "", false, 0
}
