// Package storagetest is the behaviour every storage adapter must have,
// written once against the storage.Store interface. An adapter's own test
// calls Run with a way to get a fresh store; passing it is what makes an
// adapter fit to ship:
//
//	func TestConformance(t *testing.T) {
//		storagetest.Run(t, func(t *testing.T) storage.Store { return freshStore(t) })
//	}
package storagetest

import (
	"context"
	"testing"

	"github.com/notshekhar/helm/internal/storage"
)

// Open returns an empty, migrated store for one test, closed when the test
// ends.
type Open func(t *testing.T) storage.Store

// Run runs every conformance case, each on its own fresh store.
func Run(t *testing.T, open Open) {
	cases := []struct {
		name string
		run  func(t *testing.T, s storage.Store)
	}{
		{"SeedOnlyFillsEmptyTables", seedOnlyFillsEmptyTables},
		{"UpstreamsRoundTrip", upstreamsRoundTrip},
		{"UpstreamModels", upstreamModels},
		{"PolicyVersions", policyVersions},
		{"PolicyBodyKeptAsWritten", policyBodyKeptAsWritten},
		{"CallerSecrets", callerSecrets},
		{"Overrides", overrides},
		{"Credentials", credentials},
		{"InlinePolicies", inlinePolicies},
		{"OperatorFlow", operatorFlow},
		{"AuditFilters", auditFilters},
		{"AtomicRollsBack", atomicRollsBack},
		{"UsageReplayCountsOnce", usageReplayCountsOnce},
		{"UsageLiveTotals", usageLiveTotals},
		{"UsageFilters", usageFilters},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.run(t, open(t)) })
	}
}

var ctx = context.Background()

// must fails the test on err.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
