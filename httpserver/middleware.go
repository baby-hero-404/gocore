package httpserver

import (
	"errors"
	"net/http"
	"time"

	"github.com/baby-hero-404/gocore/httpmw"
	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
	"github.com/baby-hero-404/gocore/stdres"
	"github.com/baby-hero-404/gocore/stdres/stdgin"
	"github.com/gin-gonic/gin"
)

// HeaderRequestID is the HTTP header carrying the request ID.
const HeaderRequestID = httpmw.HeaderRequestID

// RequestIDKey is the typed context key for retrieving the request ID from context.Context.
// It is an alias for stdlog.RequestIDCtxKey to ensure stdlog.WithContext() reads it automatically.
var RequestIDKey = stdlog.RequestIDCtxKey

// RequestIDMiddleware uses a valid incoming X-Request-ID or generates a UUID, attaching it to the
// request context and the response header. Invalid values (too long, unsafe characters) are replaced.
func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := c.GetHeader(HeaderRequestID)
		if !httpmw.ValidRequestID(reqID) {
			reqID = httpmw.NewRequestID()
		}

		c.Header(HeaderRequestID, reqID)

		// Attach to http.Request Context with typed key (avoids collision)
		c.Request = c.Request.WithContext(stdlog.ContextWithRequestID(c.Request.Context(), reqID))

		// Also set in Gin context for Gin-based consumers
		c.Set("request_id", reqID)

		c.Next()
	}
}

// ErrorWriterMiddleware makes every later stdgin.Error on the request, including the ones in
// RecoveryMiddleware and iamgin, answer with write instead of the standard envelope. Register it
// before RecoveryMiddleware.
func ErrorWriterMiddleware(write stdres.ErrorWriter) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(stdres.WithErrorWriter(c.Request.Context(), write))
		c.Next()
	}
}

// abortedKey marks a Gin context whose handler aborted the response with http.ErrAbortHandler.
type abortedKey struct{}

// RecoveryMiddleware recovers from panics, logs the stack trace once and answers with a 500 that does
// not contain the panic value. If the response had already started, it only logs. A panic with
// http.ErrAbortHandler closes the connection instead, as in httpmw.Recovery. Register it after
// RequestLoggerMiddleware, otherwise a panicking request gets no request log line.
func RecoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		writer := c.Writer
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			c.Abort()
			// A middleware below may have replaced the writer, for example to compress. The panic skipped
			// the code that would finish that writer, so go back to the one this middleware was given.
			c.Writer = writer
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				abortRequest(c)
				return
			}
			internalErr := httpmw.LogPanic(c.Request.Context(), rec)
			if raw, ok := connectionWriter(writer); ok && writer.Written() && refusedStatus(writer) {
				c.Writer = &unsentWriter{ResponseWriter: writer, raw: raw, status: http.StatusInternalServerError, size: -1}
			}
			if !c.Writer.Written() {
				answerError(c, internalErr)
			}
		}()
		c.Next()
		if refusedStatus(writer) {
			writer.WriteHeaderNow() // Gin would send it after the last middleware, where nothing recovers
		}
	}
}

// answerError sends err as the whole response in place of the one the handler was preparing.
func answerError(c *gin.Context, err error) {
	httpmw.DiscardBodyHeaders(c.Writer.Header())
	stdgin.RenderError(c, err)
	c.Writer.WriteHeaderNow() // an ErrorWriter may answer without a body
}

// refusedStatus reports whether w has a status that net/http refuses with a panic before sending anything.
func refusedStatus(w gin.ResponseWriter) bool {
	return w.Size() <= 0 && (w.Status() < 100 || w.Status() > 999)
}

// unsentWriter answers on the connection's own writer after net/http refused the status. Gin's writer
// already counts that response as written and would ignore another status.
type unsentWriter struct {
	gin.ResponseWriter
	raw    http.ResponseWriter
	status int
	size   int // -1 until the header is sent, as in Gin
}

func (w *unsentWriter) WriteHeader(code int) { w.status = code }

func (w *unsentWriter) WriteHeaderNow() {
	if w.size < 0 {
		w.size = 0
		w.raw.WriteHeader(w.status)
	}
}

func (w *unsentWriter) Write(b []byte) (int, error) {
	w.WriteHeaderNow()
	n, err := w.raw.Write(b)
	w.size += n
	return n, err
}

// Flush sends the header first: Gin's would let net/http send a 200.
func (w *unsentWriter) Flush() {
	w.WriteHeaderNow()
	_ = http.NewResponseController(w.raw).Flush() // like Gin's, it has no way to report an error
}

func (w *unsentWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *unsentWriter) Status() int                       { return w.status }
func (w *unsentWriter) Size() int                         { return w.size }
func (w *unsentWriter) Written() bool                     { return w.size >= 0 }

// abortRequest closes the client connection. If it cannot, it logs a warning and answers 500 unless the
// response has started.
func abortRequest(c *gin.Context) {
	err := closeConnection(c.Writer)
	if err != nil {
		stdlog.WithContext(c.Request.Context()).Warn("request aborted by handler but the connection cannot be closed",
			"path", c.Request.URL.Path, "error", err.Error())
		if !c.Writer.Written() {
			answerError(c, stderr.NewInternal("request aborted"))
			return
		}
	}
	c.Set(abortedKey{}, true)
}

// closeConnection closes the client connection behind Gin's writer. It uses the writer Gin was given,
// because Gin's own refuses to hijack after a write and panics when hijacking is not supported.
func closeConnection(w http.ResponseWriter) error {
	raw, ok := connectionWriter(w)
	if !ok {
		return stderr.NewInternal("a middleware replaced the response writer with one that has no Unwrap method")
	}
	return httpmw.CloseConnection(raw)
}

// connectionWriter unwraps w to the writer Gin was given. It fails if a middleware replaced Gin's writer
// with one that has no Unwrap method.
func connectionWriter(w http.ResponseWriter) (http.ResponseWriter, bool) {
	for {
		if _, isGin := w.(gin.ResponseWriter); !isGin {
			return w, true
		}
		wrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil, false
		}
		w = wrapper.Unwrap()
	}
}

// LoggerOption configures RequestLoggerMiddleware.
type LoggerOption func(*loggerOptions)

type loggerOptions struct {
	query bool
}

// WithQuery logs the raw query string after the path. It is off by default because query strings
// often carry personal data or credentials.
func WithQuery() LoggerOption {
	return func(o *loggerOptions) { o.query = true }
}

// RequestLoggerMiddleware logs request completion status, latency, and client IP (shared log shape
// with httpmw.RequestLogger). The client IP follows the engine's trusted proxies, see Config.
func RequestLoggerMiddleware(opts ...LoggerOption) gin.HandlerFunc {
	o := loggerOptions{}
	for _, opt := range opts {
		opt(&o)
	}
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		if raw := c.Request.URL.RawQuery; o.query && raw != "" {
			path += "?" + raw
		}

		c.Next()

		if c.GetBool(abortedKey{}) {
			status := 0
			if c.Writer.Written() {
				status = c.Writer.Status()
			}
			httpmw.LogAbortedRequest(c.Request.Context(), c.Request.Method, path, status, time.Since(start), clientIP(c))
			return
		}
		httpmw.LogRequest(c.Request.Context(), c.Request.Method, path, c.Writer.Status(), time.Since(start), clientIP(c))
	}
}

// clientIP is Gin's client IP, or the raw remote address of a peer that has none: a Unix socket
// connection, for which Gin returns the text "<nil>".
func clientIP(c *gin.Context) string {
	if ip := c.ClientIP(); ip != "" && ip != "<nil>" {
		return ip
	}
	return c.Request.RemoteAddr
}

// CORSMiddleware configures Cross-Origin Resource Sharing based on Config. The decision rules live
// in httpmw.CORSPolicy (see there): listed origins are echoed (with credentials if enabled), "*"
// answers "*" and never carries credentials, anything else gets no CORS headers.
func CORSMiddleware(cfg Config) gin.HandlerFunc {
	policy := httpmw.NewCORSPolicy(httpmw.CORSConfig{
		AllowOrigins:     cfg.AllowOrigins,
		AllowMethods:     cfg.AllowMethods,
		AllowHeaders:     cfg.AllowHeaders,
		AllowCredentials: cfg.AllowCredentials,
	})

	return func(c *gin.Context) {
		policy.Apply(c.Writer.Header(), c.GetHeader("Origin"))

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}
