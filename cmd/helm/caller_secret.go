package main

import (
	"errors"
	"fmt"

	"github.com/notshekhar/helm/internal/caller"
)

// runCallerSecret prints a new secret for a caller. The secret goes to the
// product's env (HELM_OBOE_SECRET); only the hash goes into helm's.
func runCallerSecret(args []string) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: helm caller-secret <id>   (e.g. oboe, market, internal)")
	}
	secret, hash, err := caller.NewSecret()
	if err != nil {
		return err
	}
	fmt.Printf("secret (give to the %s backend, shown once): %s\n", args[0], secret)
	fmt.Printf("add to helm's HELM_CALLER_SECRETS:            %s:%s\n", args[0], hash)
	return nil
}
