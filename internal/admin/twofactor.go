package admin

// Turning one's own 2FA on and off (operator.BeginTwoFactor). Beginning
// and turning off need a step-up: with a stolen session alone, nobody can
// lock the owner out with an authenticator of their own, or strip theirs.

func beginTwoFactor(c *call) (any, error) {
	c.target = "operator:" + c.p.AccountID
	secret, err := c.deps.Operators.BeginTwoFactor(c.ctx, c.p)
	if err != nil {
		return nil, err
	}
	return map[string]string{"totpSecret": secret}, nil // shown to scan, once
}

func confirmTwoFactor(c *call) (any, error) {
	in, err := decode[struct {
		Code string `json:"code"`
	}](c)
	if err != nil {
		return nil, err
	}
	c.target = "operator:" + c.p.AccountID
	codes, err := c.deps.Operators.ConfirmTwoFactor(c.ctx, c.p, in.Code)
	if err != nil {
		return nil, err
	}
	return map[string][]string{"recoveryCodes": codes}, nil
}

func disableTwoFactor(c *call) (any, error) {
	c.target = "operator:" + c.p.AccountID
	return map[string]bool{"ok": true}, c.deps.Operators.DisableTwoFactor(c.ctx, c.p)
}
