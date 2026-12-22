package stdres

import (
	"context"
	"net/http"
)

// ErrorWriter writes the whole error response (status, headers and body) for err. Provide one when an
// API contract needs a body other than Envelope. err may be any error: use errors.As to read a
// *stderr.Error, and do not send the text of other errors or of a cause to the client.
type ErrorWriter func(w http.ResponseWriter, r *http.Request, err error)

type errorWriterKey struct{}

// WithErrorWriter returns a copy of ctx in which WriteError, RenderError and the framework adapters
// (stdgin) answer errors with write. httpserver.WithErrorWriter and httpmw.ErrorWriter set it for
// every request.
func WithErrorWriter(ctx context.Context, write ErrorWriter) context.Context {
	return context.WithValue(ctx, errorWriterKey{}, write)
}

// ErrorWriterFromContext returns the writer stored by WithErrorWriter, or nil.
func ErrorWriterFromContext(ctx context.Context) ErrorWriter {
	write, _ := ctx.Value(errorWriterKey{}).(ErrorWriter)
	return write
}
