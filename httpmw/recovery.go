package httpmw

import (
	"context"
	"errors"
	"net/http"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
	"github.com/baby-hero-404/gocore/stdres"
)

// Recovery turns a panic in a downstream handler into a 500 response (stdres.RenderError). The panic value
// and stack are logged once with the request ID and never sent to the client. If the handler had
// already started the response, only the log is written.
//
// A handler that panics with http.ErrAbortHandler (as httputil.ReverseProxy does when an upstream
// body breaks mid-copy) asks for the connection to be aborted. Library code may not re-panic, so
// Recovery closes the connection itself (HTTP/1.x), which makes the client see a truncated response
// as an error instead of a clean end; on HTTP/2 it resets the stream. When neither is possible (test
// recorders) it logs a warning and answers 500 if nothing was written yet.
func Recovery() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				if rec := recover(); rec != nil {
					respondToPanic(w, r, tw.wroteHeader, rec)
				}
			}()
			next.ServeHTTP(tw, r)
		})
	}
}

// respondToPanic logs the recovered panic and, if the response has not started, answers with a 500
// that does not contain the panic value.
func respondToPanic(w http.ResponseWriter, r *http.Request, responseStarted bool, recovered any) {
	if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		abortConnection(w, r, responseStarted)
		return
	}
	internalErr := LogPanic(r.Context(), recovered)
	if !responseStarted {
		DiscardBodyHeaders(w.Header())
		stdres.RenderError(w, r, internalErr)
	}
}

// LogPanic logs a recovered panic value with its stack and returns the error to answer with. Call it
// from the deferred function that recovered. The Gin recovery middleware uses it too.
func LogPanic(ctx context.Context, recovered any) *stderr.Error {
	internalErr := stderr.FromPanic(recovered)
	stdlog.WithContext(ctx).Error("unhandled panic recovered",
		"error", internalErr.Err.Error(),
		"stack", string(debug.Stack()),
	)
	return internalErr
}

// abortConnection honours http.ErrAbortHandler without panicking: it takes over the connection and
// closes it so the client cannot mistake a truncated body for a complete one.
func abortConnection(w http.ResponseWriter, r *http.Request, responseStarted bool) {
	err := CloseConnection(w)
	if err == nil {
		markAborted(r.Context(), true)
		stdlog.WithContext(r.Context()).Debug("request aborted by handler; connection closed", "path", r.URL.Path)
		return
	}
	stdlog.WithContext(r.Context()).Warn("request aborted by handler but the connection cannot be closed",
		"path", r.URL.Path, "error", err.Error())
	if responseStarted {
		markAborted(r.Context(), false)
		return
	}
	DiscardBodyHeaders(w.Header())
	stdres.RenderError(w, r, stderr.NewInternal("request aborted"))
}

// DiscardBodyHeaders removes the headers that describe the body a panicking handler was going to send,
// such as its Content-Type or a compression middleware's Content-Encoding, so they do not apply to the
// error body. The Gin recovery middleware uses it too.
func DiscardBodyHeaders(h http.Header) {
	h.Del("Content-Type") // Gin keeps one that is already set
	h.Del("Content-Disposition")
	h.Del("Content-Encoding")
	h.Del("Content-Length")
}

// abortState carries an abort from Recovery to the RequestLogger outside it. It travels in the request
// context, so it also passes middleware whose response writer has no Unwrap method. It is atomic because
// the handler may still run when the logger returns, for example behind http.TimeoutHandler.
type abortState struct{ aborted, closed atomic.Bool }

type abortStateKey struct{}

// markAborted tells the RequestLogger that the handler aborted the request. closed says whether Recovery
// closed the connection.
func markAborted(ctx context.Context, closed bool) {
	if state, ok := ctx.Value(abortStateKey{}).(*abortState); ok {
		state.closed.Store(closed)
		state.aborted.Store(true)
	}
}

// CloseConnection takes over the client connection behind w and closes it, so a truncated response
// is seen as an error. An HTTP/2 connection is shared with other requests, so there it resets only the
// stream of this one. It fails when w supports neither (test recorders).
func CloseConnection(w http.ResponseWriter) error {
	controller := http.NewResponseController(w)
	conn, _, err := controller.Hijack()
	if errors.Is(err, http.ErrNotSupported) && controller.SetWriteDeadline(time.Unix(1, 0)) == nil {
		return nil // net/http resets an HTTP/2 stream whose write deadline has passed
	}
	if err != nil {
		return stderr.Wrap(stderr.CodeInternal, err, "connection cannot be taken over")
	}
	_ = conn.Close()
	return nil
}
