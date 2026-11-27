package download

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestRefusesPlainHTTP(t *testing.T) {
	_, _, err := New().Download(context.Background(), mustURL(t, "http://example.com/a.png"))
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("want ErrBlocked, got %v", err)
	}
}

// A real https server on loopback stands in for "an internal service": the
// production dialer must refuse it after DNS, whatever the URL says.
func TestRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("secret"))
	}))
	defer srv.Close()

	_, _, err := New().Download(context.Background(), mustURL(t, srv.URL))
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback must be refused, got %v", err)
	}
}

func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"10.0.0.5": false, "172.16.0.1": false, "192.168.1.1": false,
		"127.0.0.1": false, "::1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "fd00::1": false, "fe80::1": false,
	} {
		if got := public(net.ParseIP(addr)); got != want {
			t.Errorf("public(%s) = %v, want %v", addr, got, want)
		}
	}
}

// fetching tests run against a loopback TLS server, so they use a dialer
// without the private-address check; the check itself is tested above.
func testDownloader(srv *httptest.Server) *Downloader {
	d := newWithDialer(&net.Dialer{})
	d.client.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	return d
}

func TestDownloadsWithMediaType(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png; charset=binary")
		w.Write([]byte("png bytes"))
	}))
	defer srv.Close()

	data, mediaType, err := testDownloader(srv).Download(context.Background(), mustURL(t, srv.URL+"/a.png"))
	if err != nil || string(data) != "png bytes" || mediaType != "image/png" {
		t.Fatalf("got %q %q %v", data, mediaType, err)
	}
}

func TestRefusesOversizedFiles(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, maxBytes+1))
	}))
	defer srv.Close()

	_, _, err := testDownloader(srv).Download(context.Background(), mustURL(t, srv.URL))
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("want a size error, got %v", err)
	}
}

func TestRefusesRedirectToPlainHTTP(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.5/admin", http.StatusFound)
	}))
	defer srv.Close()

	_, _, err := testDownloader(srv).Download(context.Background(), mustURL(t, srv.URL))
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("want ErrBlocked, got %v", err)
	}
}
