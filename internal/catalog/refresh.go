package catalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ModelsDevURL is where helm fetches the model list.
const ModelsDevURL = "https://models.dev/api.json"

const (
	fetchTimeout = 15 * time.Second
	maxFetchSize = 64 << 20 // api.json is ~7 MB today; refuse anything absurd

	// minModels is oboe's sanity floor: a response listing fewer models than
	// this is a broken page, not a real catalog.
	minModels = 100

	// maxEndpointLoss is the share of current endpoints a refresh may drop.
	// More than that is almost surely a models.dev outage or format change,
	// and serving it would silently stop models working.
	maxEndpointLoss = 0.20
)

// Fetch downloads and parses models.dev.
func Fetch(ctx context.Context, client *http.Client, url string) (Raw, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("models.dev: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models.dev: status %d", resp.StatusCode)
	}
	raw, err := ParseRaw(io.LimitReader(resp.Body, maxFetchSize))
	if err != nil {
		return nil, err
	}
	if n := raw.ModelCount(); n < minModels {
		return nil, fmt.Errorf("models.dev: only %d models listed, want at least %d", n, minModels)
	}
	return raw, nil
}

// CheckReplacement refuses a new catalog that would drop more than
// maxEndpointLoss of the endpoints the current one serves.
func CheckReplacement(current, next *Catalog) error {
	if current == nil {
		return nil
	}
	before, after := current.EndpointCount(), next.EndpointCount()
	if float64(after) < float64(before)*(1-maxEndpointLoss) {
		return fmt.Errorf("catalog refresh would drop endpoints from %d to %d; keeping the current catalog", before, after)
	}
	return nil
}
