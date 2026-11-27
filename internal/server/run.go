package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// Addrs are where the two listeners bind.
type Addrs struct {
	API   string
	Admin string
}

// readHeaderTimeout stops a client from holding a connection open by
// sending headers slowly. Bodies and streams have no server-wide timeout:
// a reasoning model may stream for many minutes.
const readHeaderTimeout = 10 * time.Second

// Run serves both listeners until ctx is cancelled, then drains: /readyz
// turns 503, in-flight requests get up to drain to finish, and open
// streams are then ended with a shutdown error.
func (s *Server) Run(ctx context.Context, addrs Addrs, drain time.Duration) error {
	servers := []*http.Server{
		s.newHTTPServer(s.APIHandler()),
		s.newHTTPServer(s.AdminHandler()),
	}
	listeners, err := listenAll(addrs.API, addrs.Admin)
	if err != nil {
		return err
	}
	failed := make(chan error, len(servers))
	for i, srv := range servers {
		s.deps.Logger.Info("listening", "addr", listeners[i].Addr().String())
		go func() { failed <- srv.Serve(listeners[i]) }()
	}

	// Stop on a signal, or when one listener dies — then still shut the
	// other down cleanly rather than leave helm half up.
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-failed:
	}
	return errors.Join(serveErr, s.shutdown(context.WithoutCancel(ctx), servers, drain))
}

func (s *Server) newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: readHeaderTimeout}
}

// listenAll binds every address before serving any, so a taken port fails
// boot instead of leaving helm half up.
func listenAll(addrs ...string) ([]net.Listener, error) {
	var ls []net.Listener
	for _, addr := range addrs {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			for _, open := range ls {
				open.Close()
			}
			return nil, err
		}
		ls = append(ls, l)
	}
	return ls, nil
}

// shutdown drains the servers. When the drain runs out, open streams are
// told why before their connections close.
func (s *Server) shutdown(ctx context.Context, servers []*http.Server, drain time.Duration) error {
	s.draining.Store(true)
	s.deps.Logger.Info("draining", "timeout", drain)
	ctx, cancel := context.WithTimeout(ctx, drain)
	defer cancel()
	var errs []error
	for _, srv := range servers {
		errs = append(errs, srv.Shutdown(ctx))
	}
	err := errors.Join(errs...)
	if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	s.deps.Logger.Warn("drain ran out; ending open streams")
	s.cutoff.now(cutoffGrace)
	for _, srv := range servers {
		srv.Close()
	}
	return nil
}
