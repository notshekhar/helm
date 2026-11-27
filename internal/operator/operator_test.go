package operator

import (
	"context"
	"errors"
	"testing"
	"time"
)

var ctx = context.Background()

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

const password = "correct horse battery"

type world struct {
	svc   *Service
	store *MemStore
	clk   *clock
	totp  map[string]string // email → TOTP secret
}

func newWorld() *world {
	clk := &clock{t: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)}
	store := NewMemStore()
	return &world{svc: New(store, clk.now), store: store, clk: clk, totp: map[string]string{}}
}

// code is the current TOTP code for email; the clock moves a step first,
// since a step once used is refused.
func (w *world) code(email string) string {
	w.clk.advance(totpStep)
	c, _ := TOTPCode(w.totp[email], totpStepAt(w.clk.now()))
	return c
}

// setUp walks a setup link to a signed-in person, 2FA off.
func (w *world) setUp(t *testing.T, link, email string) Login {
	t.Helper()
	login, err := w.svc.Setup(ctx, link, password, Meta{})
	if err != nil {
		t.Fatal(err)
	}
	return login
}

// turnOn2FA scans and confirms an authenticator for p; returns the
// recovery codes.
func (w *world) turnOn2FA(t *testing.T, p Principal) []string {
	t.Helper()
	secret, err := w.svc.BeginTwoFactor(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	w.totp[p.Email] = secret
	codes, err := w.svc.ConfirmTwoFactor(ctx, p, w.code(p.Email))
	if err != nil {
		t.Fatal(err)
	}
	return codes
}

func (w *world) owner(t *testing.T) Login {
	link, err := w.svc.BootstrapOwner(ctx, "owner@x.test", false)
	if err != nil {
		t.Fatal(err)
	}
	return w.setUp(t, link, "owner@x.test")
}

func (w *world) invite(t *testing.T, by Principal, email string, role Role) Login {
	t.Helper()
	link, err := w.svc.Invite(ctx, by, email, role)
	if err != nil {
		t.Fatal(err)
	}
	return w.setUp(t, link, email)
}

func TestTOTPMatchesRFC6238(t *testing.T) {
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	if got, _ := TOTPCode(secret, 59/30); got != "287082" { // RFC 6238 appendix B, T=59, last 6 digits
		t.Errorf("code %s", got)
	}
}

func TestPasswords(t *testing.T) {
	h, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := CheckPassword(h, password); !ok {
		t.Error("right password refused")
	}
	if ok, _ := CheckPassword(h, password+"!"); ok {
		t.Error("wrong password accepted")
	}
	if _, err := HashPassword("short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("short: %v", err)
	}
}

func TestSetupThenLogin(t *testing.T) {
	w := newWorld()
	first := w.owner(t)
	if first.Principal.Role != Owner || first.Principal.TwoFactor {
		t.Fatalf("setup: %+v", first)
	}
	if _, err := w.svc.BootstrapOwner(ctx, "second@x.test", false); !errors.Is(err, ErrOwnerExists) {
		t.Errorf("second bootstrap: %v", err)
	}
	login, err := w.svc.Login(ctx, "OWNER@x.test ", password, "", Meta{IP: "1.2.3.4"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := w.svc.Session(ctx, login.SessionSecret)
	if err != nil || p.Email != "owner@x.test" || !p.SteppedUp {
		t.Fatalf("session: %+v %v", p, err)
	}
	// The link is spent.
	if _, err := w.svc.Setup(ctx, "whatever", password, Meta{}); !errors.Is(err, ErrInviteInvalid) {
		t.Errorf("unknown link: %v", err)
	}
}

func TestLoginSecondFactor(t *testing.T) {
	w := newWorld()
	recoveryCodes := w.turnOn2FA(t, w.owner(t).Principal)
	code := w.code("owner@x.test")
	if _, err := w.svc.Login(ctx, "owner@x.test", password, code, Meta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Login(ctx, "owner@x.test", password, code, Meta{}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("replayed code: %v", err)
	}
	recovery := recoveryCodes[0]
	if _, err := w.svc.Login(ctx, "owner@x.test", password, recovery, Meta{}); err != nil {
		t.Errorf("recovery code: %v", err)
	}
	if _, err := w.svc.Login(ctx, "owner@x.test", password, recovery, Meta{}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("recovery code used twice: %v", err)
	}
}

func TestLockout(t *testing.T) {
	w := newWorld()
	w.owner(t)
	for range lockoutAttempts {
		w.svc.Login(ctx, "owner@x.test", "wrong password!!", "000000", Meta{})
	}
	if _, err := w.svc.Login(ctx, "owner@x.test", password, "", Meta{}); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked account let in: %v", err)
	}
	w.clk.advance(lockoutFor)
	if _, err := w.svc.Login(ctx, "owner@x.test", password, "", Meta{}); err != nil {
		t.Fatalf("after the lock: %v", err)
	}
	if _, err := w.svc.Login(ctx, "nobody@x.test", password, "123456", Meta{}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("unknown email: %v", err)
	}
}

func TestRoleRules(t *testing.T) {
	w := newWorld()
	owner := w.owner(t).Principal
	admin := w.invite(t, owner, "admin@x.test", Admin).Principal
	viewer := w.invite(t, admin, "viewer@x.test", Viewer).Principal

	if _, err := w.svc.Invite(ctx, admin, "a2@x.test", Admin); !errors.Is(err, ErrForbidden) {
		t.Errorf("admin granting admin: %v", err)
	}
	if _, err := w.svc.Invite(ctx, viewer, "v2@x.test", Viewer); !errors.Is(err, ErrForbidden) {
		t.Errorf("viewer inviting: %v", err)
	}
	if err := w.svc.SetRole(ctx, admin, owner.AccountID, Viewer); !errors.Is(err, ErrForbidden) {
		t.Errorf("admin demoting an owner: %v", err)
	}
	if err := w.svc.SetRole(ctx, admin, viewer.AccountID, Operator); err != nil {
		t.Errorf("admin promoting viewer to operator: %v", err)
	}
	if err := w.svc.SetRole(ctx, owner, owner.AccountID, Admin); !errors.Is(err, ErrOwnRole) {
		t.Errorf("own role: %v", err)
	}
}

func TestLastOwnerStays(t *testing.T) {
	w := newWorld()
	owner := w.owner(t).Principal
	second := w.invite(t, owner, "o2@x.test", Owner).Principal

	if err := w.svc.SetRole(ctx, second, owner.AccountID, Admin); err != nil {
		t.Fatalf("demoting one of two owners: %v", err)
	}
	if err := w.svc.Deactivate(ctx, second, second.AccountID); !errors.Is(err, ErrLastOwner) {
		t.Errorf("deactivating the last owner: %v", err)
	}
}

func TestSessionsEnd(t *testing.T) {
	w := newWorld()
	login := w.owner(t)
	if err := w.svc.ChangePassword(ctx, login.Principal, password, "another long password"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Session(ctx, login.SessionSecret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("session survived a password change: %v", err)
	}
	fresh, _ := w.svc.Login(ctx, "owner@x.test", "another long password", "", Meta{})
	w.clk.advance(SessionIdle + time.Second)
	if _, err := w.svc.Session(ctx, fresh.SessionSecret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("idle session: %v", err)
	}
}

func TestStepUp(t *testing.T) {
	w := newWorld()
	login := w.owner(t)
	w.clk.advance(15 * time.Minute)
	p, _ := w.svc.Session(ctx, login.SessionSecret)
	if p.SteppedUp {
		t.Fatal("a 15-minute-old login still counts as a step-up")
	}
	if err := w.svc.StepUp(ctx, p, "", "123456"); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("a code stepped up an account with no 2FA: %v", err)
	}
	if err := w.svc.StepUp(ctx, p, password, ""); err != nil {
		t.Fatal(err)
	}
	if p, _ = w.svc.Session(ctx, login.SessionSecret); !p.SteppedUp {
		t.Error("step-up didn't take")
	}
	w.turnOn2FA(t, p)
	w.clk.advance(15 * time.Minute)
	p, _ = w.svc.Session(ctx, login.SessionSecret)
	if err := w.svc.StepUp(ctx, p, "", w.code("owner@x.test")); err != nil {
		t.Fatalf("a code, with 2FA on: %v", err)
	}
}

// 2FA stays off until the person turns it on, and only a matching code
// switches it on; off again, the password alone signs in.
func TestTwoFactorIsOptIn(t *testing.T) {
	w := newWorld()
	p := w.owner(t).Principal
	secret, err := w.svc.BeginTwoFactor(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Login(ctx, "owner@x.test", password, "", Meta{}); err != nil {
		t.Fatalf("a scan not yet confirmed already asks for codes: %v", err)
	}
	if _, err := w.svc.ConfirmTwoFactor(ctx, p, "000000"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("a wrong code turned 2FA on: %v", err)
	}
	w.totp[p.Email] = secret
	if _, err := w.svc.ConfirmTwoFactor(ctx, p, w.code(p.Email)); err != nil {
		t.Fatal(err)
	}
	for range lockoutAttempts + 1 {
		if _, err := w.svc.Login(ctx, "owner@x.test", password, "", Meta{}); !errors.Is(err, ErrCodeRequired) {
			t.Fatalf("no code, 2FA on: %v", err)
		}
	}
	if _, err := w.svc.Login(ctx, "owner@x.test", "wrong password!!", "", Meta{}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("a wrong password is told a code is needed: %v", err)
	}
	login, err := w.svc.Login(ctx, "owner@x.test", password, w.code(p.Email), Meta{})
	if err != nil || !login.Principal.TwoFactor {
		t.Fatalf("asking for the code counted as failures: %+v %v", login, err)
	}
	if err := w.svc.DisableTwoFactor(ctx, login.Principal); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Login(ctx, "owner@x.test", password, "", Meta{}); err != nil {
		t.Errorf("2FA off still asks for a code: %v", err)
	}
}

// A reset stops the old password and 2FA at once; the link sets a new
// password and leaves 2FA off.
func TestResetSignIn(t *testing.T) {
	w := newWorld()
	owner := w.owner(t).Principal
	admin := w.invite(t, owner, "admin@x.test", Admin).Principal
	w.turnOn2FA(t, admin)
	link, err := w.svc.Reset2FA(ctx, owner, admin.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Login(ctx, "admin@x.test", password, w.code("admin@x.test"), Meta{}); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("the old password and code still work: %v", err)
	}
	back, err := w.svc.Setup(ctx, link, "a brand new password", Meta{})
	if err != nil || back.Principal.TwoFactor || back.Principal.Role != Admin {
		t.Fatalf("after the link: %+v %v", back, err)
	}
}

func TestTokens(t *testing.T) {
	w := newWorld()
	owner := w.owner(t).Principal
	admin := w.invite(t, owner, "admin@x.test", Admin).Principal

	if _, _, err := w.svc.NewToken(ctx, admin, "ci", Owner, time.Hour, false); !errors.Is(err, ErrForbidden) {
		t.Errorf("token above own role: %v", err)
	}
	if _, _, err := w.svc.NewToken(ctx, admin, "ci", Admin, time.Hour, true); !errors.Is(err, ErrForbidden) {
		t.Errorf("admin step-up token: %v", err)
	}
	if _, _, err := w.svc.NewToken(ctx, owner, "ci", Owner, 2*StepUpTokenTTL, true); !errors.Is(err, ErrBadTTL) {
		t.Errorf("long step-up token: %v", err)
	}
	secret, tok, err := w.svc.NewToken(ctx, admin, "ci", Admin, time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := w.svc.Token(ctx, secret); err != nil || p.Role != Admin || p.SteppedUp {
		t.Fatalf("token: %+v %v", p, err)
	}
	// Demoting the person demotes the token.
	w.svc.SetRole(ctx, owner, admin.AccountID, Viewer)
	if p, _ := w.svc.Token(ctx, secret); p.Role != Viewer {
		t.Errorf("after demotion: %s", p.Role)
	}
	w.svc.RevokeToken(ctx, admin, admin.AccountID, tok.ID)
	if _, err := w.svc.Token(ctx, secret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("revoked token: %v", err)
	}
	other, _, _ := w.svc.NewToken(ctx, owner, "short", Viewer, time.Minute, false)
	w.clk.advance(time.Minute)
	if _, err := w.svc.Token(ctx, other); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expired token: %v", err)
	}
}

func TestDeactivateEndsEverything(t *testing.T) {
	w := newWorld()
	owner := w.owner(t).Principal
	op := w.invite(t, owner, "op@x.test", Operator)
	secret, _, _ := w.svc.NewToken(ctx, op.Principal, "ci", Operator, time.Hour, false)
	if err := w.svc.Deactivate(ctx, owner, op.Principal.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Session(ctx, op.SessionSecret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("session: %v", err)
	}
	if _, err := w.svc.Token(ctx, secret); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("token: %v", err)
	}
}
