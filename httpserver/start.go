package httpserver

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
)

// Start serves HTTP until the server fails or ctx is cancelled, then shuts down gracefully.
func (s *serverImpl) Start(ctx context.Context) error {
	// Requests inherit ctx's values (request IDs, loggers) but not its cancellation, so
	// cancelling ctx starts a graceful shutdown instead of aborting in-flight requests.
	s.httpServer.BaseContext = func(net.Listener) context.Context { return context.WithoutCancel(ctx) }

	addr := s.httpServer.Addr
	if s.listener != nil {
		addr = s.listener.Addr().String()
	}
	stdlog.WithContext(ctx).Info("http server starting", "addr", addr)

	// The goroutine is owned by this function: every return path below waits for it.
	serveErr := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if s.listener != nil {
			serveErr <- s.httpServer.Serve(s.listener)
			return
		}
		serveErr <- s.httpServer.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return stderr.Wrap(stderr.CodeInternal, err, "http server failed to start")
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.ShutdownTimeout)
		defer cancel()
		err := s.Shutdown(shutdownCtx)
		if err != nil {
			// Graceful shutdown ran out of time (for example a long-lived stream): drop the
			// remaining connections instead of leaving them open until the process exits.
			_ = s.httpServer.Close()
		}
		<-stopped // the serve call has returned (after Shutdown it is always http.ErrServerClosed)
		return err
	}
}
