package stdres

import (
	"context"
	"errors"
	"net/http"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
)

// Envelope is the standard JSON response envelope for API endpoints.
type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Key       string `json:"key,omitempty"`  // i18n key; clients translate by Code/Key
	Args      []any  `json:"args,omitempty"` // i18n arguments for Key
	Data      any    `json:"data,omitempty"`
	Details   any    `json:"details,omitempty"`
	RequestID string `json:"request_id,omitempty"` // trace id, same as the X-Request-ID header
}

// Success creates an Envelope with Code 0 and "success" message.
func Success(data any) Envelope {
	return Envelope{
		Code:    int(stderr.CodeOK),
		Message: "success",
		Data:    data,
	}
}

// SuccessCtx is Success plus the request ID found in ctx, so success responses carry the same
// trace id as error responses and the X-Request-ID header.
func SuccessCtx(ctx context.Context, data any) Envelope {
	env := Success(data)
	env.RequestID = requestIDFromContext(ctx)
	return env
}

// FromError transforms any error into a standardized Envelope and corresponding HTTP status code.
// If err is a *stderr.Error, its code, status, message, and details are extracted.
// If a translator is available (via parameter or ctx), error message keys are translated.
func FromError(ctx context.Context, err error, translator ...Translator) (Envelope, int) {
	if err == nil {
		return Success(nil), http.StatusOK
	}

	var tr Translator
	if len(translator) > 0 && translator[0] != nil {
		tr = translator[0]
	} else if ctx != nil {
		tr = TranslatorFromContext(ctx)
	}

	var stdErr *stderr.Error
	if errors.As(err, &stdErr) {
		message := stdErr.Message
		if tr != nil && stdErr.Key != "" {
			translated := tr.Translate(ctx, stdErr.Key, stdErr.Args...)
			if translated != "" {
				message = translated
			}
		}

		var details any
		if len(stdErr.Details) > 0 {
			details = stdErr.Details
		}

		return Envelope{
			Code:      int(stdErr.Code),
			Message:   message,
			Key:       stdErr.Key,
			Args:      stdErr.Args,
			Details:   details,
			RequestID: requestIDFromContext(ctx),
		}, stdErr.HTTPStatus()
	}

	// Unknown / plain Go error: map to 500 Internal Server Error. The raw text may contain driver
	// messages, hostnames or DSNs, so it is never sent to the client; transports log it instead.
	return Envelope{
		Code:      int(stderr.CodeInternal),
		Message:   "internal server error",
		RequestID: requestIDFromContext(ctx),
	}, http.StatusInternalServerError
}

// LogServerError logs err, including its cause, when it is answered with a 5xx status: a
// *stderr.Error with such a code, or any unclassified error. The client never sees the cause, so this
// is the only place it surfaces. Transport adapters call it before responding.
func LogServerError(ctx context.Context, err error) {
	if err == nil {
		return
	}
	var stdErr *stderr.Error
	if errors.As(err, &stdErr) && stdErr.HTTPStatus() < http.StatusInternalServerError {
		return
	}
	stdlog.WithContext(ctx).Error("request failed with a server error", "error", err.Error())
}

func requestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(stdlog.RequestIDCtxKey).(string)
	return id
}
