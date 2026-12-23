package httpmw

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/baby-hero-404/gocore/stdlog"
)

// LogRequest logs one completed request at a level derived from the status: ERROR for 5xx, WARN
// for 4xx, INFO otherwise. The Gin request logger uses it too, so both stacks log the same shape.
func LogRequest(ctx context.Context, method, path string, status int, latency time.Duration, clientIP string) {
	logger := requestLog(ctx, method, path, status, latency, clientIP)
	switch {
	case status >= 500:
		logger.Error("http request failed")
	case status >= 400:
		logger.Warn("http client error")
	default:
		logger.Info("http request completed")
	}
}

// LogAbortedRequest logs at WARN one request whose connection was closed on http.ErrAbortHandler. status
// is the one already sent to the client, or 0 if none was. The Gin request logger uses it too.
func LogAbortedRequest(ctx context.Context, method, path string, status int, latency time.Duration, clientIP string) {
	requestLog(ctx, method, path, status, latency, clientIP).Warn("http request aborted")
}

func requestLog(ctx context.Context, method, path string, status int, latency time.Duration, clientIP string) stdlog.Logger {
	return stdlog.WithContext(ctx).With(
		"method", method,
		"path", path,
		"status", status,
		"latency", latency.String(),
		"client_ip", clientIP,
	)
}

// statusWriter records the status code and bytes written. It keeps the optional interfaces that
// streaming and WebSocket handlers rely on: Flush, Hijack, and Unwrap (for http.ResponseController).
type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	assumed101  bool // status was set by Hijack, not sent through WriteHeader
}

func (w *statusWriter) WriteHeader(code int) {
	w.ResponseWriter.WriteHeader(code) // first: it panics on an invalid code, and then nothing was sent
	// 1xx responses such as 103 Early Hints precede the final one; only 101 ends the HTTP exchange.
	informational := code >= 100 && code < 200 && code != http.StatusSwitchingProtocols
	if !w.wroteHeader && !informational {
		w.status = code
		w.wroteHeader = true
	}
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(b)
}

// Flush forwards to the underlying writer so SSE and chunked responses keep streaming.
func (w *statusWriter) Flush() { _ = w.FlushError() }

// FlushError is Flush for http.ResponseController. It also finds a flusher behind writers that only have
// Unwrap, and reports http.ErrNotSupported if there is none.
func (w *statusWriter) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if !w.wroteHeader && !errors.Is(err, http.ErrNotSupported) {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return err
}

// Hijack forwards to the underlying writer so WebSocket upgrades work through the logger.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil && !w.wroteHeader {
		w.status = http.StatusSwitchingProtocols
		w.wroteHeader = true
		w.assumed101 = true
	}
	return conn, rw, err
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// LoggerOption configures RequestLogger.
type LoggerOption func(*loggerOptions)

type loggerOptions struct {
	clientIP func(*http.Request) string
	query    bool
}

// WithQuery logs the raw query string after the path. It is off by default because query strings
// often carry personal data or credentials (search terms, file names, reset tokens).
func WithQuery() LoggerOption {
	return func(o *loggerOptions) { o.query = true }
}

// WithClientIP sets how the logged client IP is resolved. The default is the connection's remote
// address, which behind a reverse proxy is the proxy. Pass a resolver that only trusts forwarding
// headers from known proxies, for example Chi's trusted-proxy middleware:
//
//	r.Use(chimw.ClientIPFromXFF("10.0.0.0/8"))
//	r.Use(httpmw.RequestLogger(httpmw.WithClientIP(func(r *http.Request) string {
//	    return chimw.GetClientIP(r.Context())
//	})))
//
// Do not use middleware that copies X-Forwarded-For or X-Real-IP into RemoteAddr without checking
// who sent them (such as Chi's deprecated RealIP): any client can then choose its logged address.
func WithClientIP(resolve func(*http.Request) string) LoggerOption {
	return func(o *loggerOptions) {
		if resolve != nil {
			o.clientIP = resolve
		}
	}
}

// RequestLogger logs method, path (without the query unless WithQuery is given), status, latency and client IP once per request.
// The client IP is the connection's remote address unless WithClientIP says otherwise.
// Put it outside Recovery: a panic skips every middleware between the handler and Recovery.
func RequestLogger(opts ...LoggerOption) Middleware {
	o := loggerOptions{clientIP: clientIP}
	for _, opt := range opts {
		opt(&o)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

			state, ok := r.Context().Value(abortStateKey{}).(*abortState)
			if !ok { // otherwise share the one of a RequestLogger further out
				state = &abortState{}
				r = r.WithContext(context.WithValue(r.Context(), abortStateKey{}, state))
			}

			next.ServeHTTP(sw, r)

			path := r.URL.Path
			if o.query && r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			if state.aborted.Load() {
				status := sw.status
				if state.closed.Load() && (sw.assumed101 || !sw.wroteHeader) {
					status = 0 // nothing was sent; a 101 was assumed by the Hijack that closed the connection
				}
				LogAbortedRequest(r.Context(), r.Method, path, status, time.Since(start), o.clientIP(r))
				return
			}
			LogRequest(r.Context(), r.Method, path, sw.status, time.Since(start), o.clientIP(r))
		})
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
