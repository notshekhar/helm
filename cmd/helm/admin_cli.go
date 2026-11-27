package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/secret"
	"github.com/notshekhar/helm/internal/storage"
)

// adminCommands are run on the server itself, by whoever runs helm — the
// one way in when there's no owner yet, or every owner is locked out.
var adminCommands = []command{
	{"create-owner", "<email>: the first owner's setup token", func(args []string) error { return ownerSetup(args, false) }},
	{"reset-owner", "<email>: a new setup token for an owner locked out", func(args []string) error { return ownerSetup(args, true) }},
	{"rotate-kek", "re-wrap every stored key with HELM_KEK_NEXT", runRotateKEK},
}

func runAdmin(args []string) error {
	if len(args) > 0 {
		for _, c := range adminCommands {
			if c.name == args[0] {
				return c.run(args[1:])
			}
		}
	}
	fmt.Fprintln(os.Stderr, "usage: helm admin <command>")
	for _, c := range adminCommands {
		fmt.Fprintf(os.Stderr, "  %-14s %s\n", c.name, c.summary)
	}
	return errors.New("unknown admin command")
}

func ownerSetup(args []string, reset bool) error {
	if len(args) != 1 {
		return errors.New("usage: helm admin create-owner <email>")
	}
	ctx := context.Background()
	db, err := openForCommand(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	token, err := inviteOwner(ctx, db, args[0], reset)
	if err != nil {
		return err
	}
	fmt.Printf("setup token for %s (valid %s, shown once):\n  %s\n", args[0], operator.InviteValidFor, token)
	fmt.Println("open <admin address>/dashboard/#/setup/<token>, or POST it to /admin/setup and /admin/setup/confirm")
	return nil
}

// inviteOwner makes an owner's one-time setup token. Without reset it fails
// with operator.ErrOwnerExists once an owner has set up.
func inviteOwner(ctx context.Context, db storage.Store, email string, reset bool) (token string, err error) {
	action := map[bool]string{false: "operator.owner.create", true: "operator.owner.reset"}[reset]
	err = db.Atomic(ctx, func(ctx context.Context) error {
		if token, err = operator.New(db.Operators(), time.Now).BootstrapOwner(ctx, email, reset); err != nil {
			return err
		}
		return db.AppendAudit(ctx, audit.Entry{Action: action, Target: "operator:" + email, UserAgent: "helm admin"})
	})
	return token, err
}

// runRotateKEK re-wraps every stored key under HELM_KEK_NEXT in one
// transaction, then checks each one opens. Swap the variables after.
func runRotateKEK([]string) error {
	ring, err := secret.LoadKeyring(os.Getenv)
	if err != nil {
		return err
	}
	if !ring.Rotating() {
		return errors.New("set HELM_KEK_NEXT to the new key first")
	}
	ctx := context.Background()
	db, err := openForCommand(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	var n int
	err = db.Atomic(ctx, func(ctx context.Context) error {
		sealed, err := db.SealedCredentials(ctx)
		if err != nil {
			return err
		}
		for _, s := range sealed {
			fresh, err := ring.Rewrap(s.Value)
			if err != nil {
				return fmt.Errorf("%s: %w", s.UpstreamID, err)
			}
			if _, err := ring.Open(fresh, storage.CredentialAAD(s.UpstreamID)); err != nil {
				return fmt.Errorf("%s doesn't open after re-wrapping: %w", s.UpstreamID, err)
			}
			if err := db.ResealCredential(ctx, s.UpstreamID, fresh); err != nil {
				return err
			}
		}
		n = len(sealed)
		return db.AppendAudit(ctx, audit.Entry{Action: "kek.rotate", After: map[string]int{"keys": n}, UserAgent: "helm admin"})
	})
	if err != nil {
		return err
	}
	fmt.Printf("re-wrapped %d stored keys. Now set HELM_KEK to the new key, unset HELM_KEK_NEXT, and restart.\n", n)
	return nil
}
