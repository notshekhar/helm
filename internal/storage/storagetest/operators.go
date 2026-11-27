package storagetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/storage"
)

// The operator rules over the adapter's tables: bootstrap, setup, login,
// session, 2FA on and off, one-use recovery code, token.
func operatorFlow(t *testing.T, s storage.Store) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	svc := operator.New(s.Operators(), func() time.Time { return now })

	link, err := svc.BootstrapOwner(ctx, "owner@x.test", false)
	must(t, err)
	first, err := svc.Setup(ctx, link, "correct horse battery", operator.Meta{IP: "127.0.0.1"})
	must(t, err)
	if _, err := svc.Session(ctx, first.SessionSecret); err != nil {
		t.Fatalf("session: %v", err)
	}
	recovery := turnOn2FA(t, svc, first.Principal, &now)
	login, err := svc.Login(ctx, "owner@x.test", "correct horse battery", recovery[3], operator.Meta{})
	if err != nil || !login.Principal.TwoFactor {
		t.Fatalf("recovery login: %+v %v", login, err)
	}
	if _, err := svc.Login(ctx, "owner@x.test", "correct horse battery", recovery[3], operator.Meta{}); err == nil {
		t.Fatal("a recovery code worked twice")
	}
	must(t, svc.DisableTwoFactor(ctx, login.Principal))
	if _, err := svc.Login(ctx, "owner@x.test", "correct horse battery", "", operator.Meta{}); err != nil {
		t.Fatalf("2FA off, password only: %v", err)
	}
	secret, _, err := svc.NewToken(ctx, login.Principal, "ci", operator.Viewer, time.Hour, false)
	must(t, err)
	if p, err := svc.Token(ctx, secret); err != nil || p.Role != operator.Viewer {
		t.Fatalf("token: %+v %v", p, err)
	}
	if _, err := svc.BootstrapOwner(ctx, "second@x.test", false); !errors.Is(err, operator.ErrOwnerExists) {
		t.Errorf("a second first owner: %v", err)
	}
}

// turnOn2FA scans and confirms an authenticator; returns the recovery codes.
func turnOn2FA(t *testing.T, svc *operator.Service, p operator.Principal, now *time.Time) []string {
	t.Helper()
	secret, err := svc.BeginTwoFactor(ctx, p)
	must(t, err)
	*now = now.Add(30 * time.Second)
	code, _ := operator.TOTPCode(secret, now.Unix()/30)
	codes, err := svc.ConfirmTwoFactor(ctx, p, code)
	must(t, err)
	return codes
}

func auditFilters(t *testing.T, s storage.Store) {
	must(t, s.AppendAudit(ctx, audit.Entry{Action: "policy.update", Target: "policy:x", After: map[string]any{"v": 2}}))
	must(t, s.AppendAudit(ctx, audit.Entry{Action: "upstream.toggle", Target: "upstream:gw"}))
	entries, err := s.ListAudit(ctx, audit.Filter{Target: "policy:x"})
	must(t, err)
	if len(entries) != 1 || entries[0].After.(map[string]any)["v"] != 2.0 {
		t.Fatalf("by target, with its JSON: %+v", entries)
	}
	if all, _ := s.ListAudit(ctx, audit.Filter{}); len(all) != 2 || all[0].Action != "upstream.toggle" {
		t.Errorf("newest first: %+v", all)
	}
}

// A change that fails takes everything it wrote with it, audit included;
// a nested Atomic joins the outer one.
func atomicRollsBack(t *testing.T, s storage.Store) {
	boom := errors.New("boom")
	err := s.Atomic(ctx, func(ctx context.Context) error {
		must(t, s.AppendAudit(ctx, audit.Entry{Action: "credential.replace"}))
		return s.Atomic(ctx, func(ctx context.Context) error {
			must(t, s.PutUpstream(ctx, gateway))
			return boom
		})
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if entries, _ := s.ListAudit(ctx, audit.Filter{}); len(entries) != 0 {
		t.Errorf("rolled-back entry kept: %+v", entries)
	}
	if ups, _ := s.ListUpstreams(ctx); len(ups) != 0 {
		t.Errorf("rolled-back upstream kept: %+v", ups)
	}
}
