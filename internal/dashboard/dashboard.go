// Package dashboard serves the operators' console: one HTML file, built
// from helm/dashboard and embedded, talking only to /admin/*.
package dashboard

import (
	_ "embed"
	"net/http"
)

// page is helm/dashboard's single-file build. `bun run build` there
// writes it; it's committed, so the Go build needs no JavaScript tools.
//
//go:embed dist/index.html
var page []byte

// csp allows the inlined script, styles and fonts and nothing else: no
// other origin, no frames, no form posts away.
const csp = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; font-src data:; " +
	"img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Handler serves the page at /dashboard/; routing inside it is by #hash,
// so every path below gets the same file.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /dashboard", http.RedirectHandler("/dashboard/", http.StatusMovedPermanently))
	mux.HandleFunc("GET /dashboard/", serve)
	return mux
}

func serve(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	w.Write(page)
}
