// Package download fetches file URLs from prompts that an upstream can't
// fetch itself. helm runs on the private network, so a URL in a user's
// prompt must never reach anything that isn't on the public internet.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

const (
	maxBytes = 32 << 20 // a model's context is far smaller than this
	timeout  = 20 * time.Second
)

// ErrBlocked is a URL helm refuses to fetch.
var ErrBlocked = errors.New("url not allowed")

// Downloader is pigo's ai.Downloader, fenced off from private networks.
type Downloader struct {
	client *http.Client
}

// New returns a Downloader whose dialer refuses private, loopback,
// link-local and metadata addresses.
func New() *Downloader {
	return newWithDialer(&net.Dialer{Timeout: 10 * time.Second, Control: refusePrivate})
}

func newWithDialer(d *net.Dialer) *Downloader {
	transport := &http.Transport{DialContext: d.DialContext, Proxy: nil, ForceAttemptHTTP2: true}
	return &Downloader{client: &http.Client{
		Transport: transport,
		Timeout:   timeout,
		// Every hop is checked like the first: a public URL must not
		// redirect into the private network.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return checkScheme(req.URL)
		},
	}}
}

// Download fetches u and reports its media type.
func (d *Downloader) Download(ctx context.Context, u *url.URL) ([]byte, string, error) {
	if err := checkScheme(u); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("fetching %s: HTTP %d", u.Redacted(), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxBytes {
		return nil, "", fmt.Errorf("%s is larger than %d MiB", u.Redacted(), maxBytes>>20)
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return data, mediaType, nil
}

func checkScheme(u *url.URL) error {
	if u.Scheme != "https" {
		return fmt.Errorf("%w: only https is fetched, got %q", ErrBlocked, u.Scheme)
	}
	return nil
}

// refusePrivate runs after DNS, on the address actually dialled, so a
// hostname that resolves to 10.0.0.5 is caught too.
func refusePrivate(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !public(ip) {
		return fmt.Errorf("%w: %s is not a public address", ErrBlocked, host)
	}
	return nil
}

func public(ip net.IP) bool {
	return !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip.IsInterfaceLocalMulticast() || sharedAddressSpace.Contains(ip))
}

// sharedAddressSpace is carrier-grade NAT (RFC 6598), private in practice
// but not covered by IsPrivate. Cloud metadata (169.254.169.254) is
// link-local and already refused.
var sharedAddressSpace = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}
