package stdres

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
)

type encodeFailedKey struct{}

// WriteJSON writes v as JSON with the given HTTP status. A v that cannot be encoded (NaN, a channel) is
// answered with WriteError and status 500 instead.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(v); err != nil {
		err = stderr.Wrap(stderr.CodeInternal, err, "failed to encode response")
		if r.Context().Value(encodeFailedKey{}) != nil { // the error response cannot be encoded either
			LogServerError(r.Context(), err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		WriteError(w, r.WithContext(context.WithValue(r.Context(), encodeFailedKey{}, true)), err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(body.Bytes()); err != nil {
		stdlog.WithContext(r.Context()).Error("write json response", "error", err.Error())
	}
}

// WriteOK responds with HTTP 200 and the standard success envelope.
func WriteOK(w http.ResponseWriter, r *http.Request, data any) {
	WriteJSON(w, r, http.StatusOK, SuccessCtx(r.Context(), data))
}

// WriteCreated responds with HTTP 201 and the created envelope.
func WriteCreated(w http.ResponseWriter, r *http.Request, data any) {
	WriteJSON(w, r, http.StatusCreated, Envelope{
		Code:      int(stderr.CodeOK),
		Message:   "created",
		Data:      data,
		RequestID: requestIDFromContext(r.Context()),
	})
}

// WriteNoContent responds with HTTP 204.
func WriteNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// WriteError logs err when it is a server error (see LogServerError) and responds with RenderError.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	LogServerError(r.Context(), err)
	RenderError(w, r, err)
}

// RenderError responds with err without logging it, for callers that already did. It uses the
// ErrorWriter on the request context if there is one, otherwise the standard error envelope. A
// translator set on the request context via WithTranslator is applied to the envelope.
func RenderError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	if write := ErrorWriterFromContext(r.Context()); write != nil {
		write(w, r, err)
		return
	}
	env, status := FromError(r.Context(), err)
	WriteJSON(w, r, status, env)
}

// WriteValidationError responds with the envelope for a request binding/validation error.
func WriteValidationError(w http.ResponseWriter, r *http.Request, target any, err error) {
	WriteError(w, r, ValidationError(target, err))
}
