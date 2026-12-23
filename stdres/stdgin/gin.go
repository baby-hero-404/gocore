// Package stdgin adapts the stdres response envelope to Gin.
package stdgin

import (
	"context"
	"net/http"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
	"github.com/baby-hero-404/gocore/stdres"
	"github.com/gin-gonic/gin"
)

// requestContext returns the request's context, or Background for a bare gin context (tests,
// handlers invoked without a request).
func requestContext(c *gin.Context) context.Context {
	if c == nil || c.Request == nil {
		return context.Background()
	}
	return c.Request.Context()
}

// writeJSON is c.JSON, except that an env that cannot be encoded is answered with a 500. Gin would send
// status and an empty body.
func writeJSON(c *gin.Context, status int, env stdres.Envelope) {
	before := len(c.Errors)
	c.JSON(status, env)
	if len(c.Errors) > before && !c.Writer.Written() {
		Error(c, stderr.Wrap(stderr.CodeInternal, c.Errors.Last().Err, "failed to encode response"))
	}
}

// OK responds with HTTP 200 and standard success envelope.
func OK(c *gin.Context, data any) {
	writeJSON(c, http.StatusOK, stdres.SuccessCtx(requestContext(c), data))
}

// Created responds with HTTP 201 and created envelope.
func Created(c *gin.Context, data any) {
	writeJSON(c, http.StatusCreated, stdres.Envelope{
		Code:      int(stderr.CodeOK),
		Message:   "created",
		Data:      data,
		RequestID: stdres.SuccessCtx(requestContext(c), nil).RequestID,
	})
}

// NoContent responds with HTTP 204.
func NoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
	c.Writer.WriteHeaderNow()
}

// JSON sends data with custom HTTP status code wrapped in success envelope if not already an Envelope.
func JSON(c *gin.Context, status int, data any) {
	if env, ok := data.(stdres.Envelope); ok {
		writeJSON(c, status, env)
		return
	}
	env := stdres.SuccessCtx(requestContext(c), data)
	writeJSON(c, status, env)
}

// Error logs err when it is a server error (see stdres.LogServerError), responds with RenderError and
// aborts the Gin context.
func Error(c *gin.Context, err error) {
	if err == nil {
		return
	}
	stdres.LogServerError(requestContext(c), err)
	RenderError(c, err)
}

// RenderError responds with err without logging it and aborts the Gin context. It uses the
// stdres.ErrorWriter on the request context if there is one, otherwise the standard error envelope.
func RenderError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if write := stdres.ErrorWriterFromContext(requestContext(c)); write != nil {
		c.Abort()
		write(c.Writer, c.Request, err)
		return
	}

	var ctxTranslator stdres.Translator
	if val, exists := c.Get("translator"); exists {
		if t, ok := val.(stdres.Translator); ok {
			ctxTranslator = t
		}
	}

	env, status := stdres.FromError(requestContext(c), err, ctxTranslator)
	c.AbortWithStatusJSON(status, env)
}

// HandleValidationErrors inspects request binding errors and responds with formatted validation details.
func HandleValidationErrors(c *gin.Context, target any, err error) {
	stdErr := stdres.ValidationError(target, err)
	if stdErr.Code == stderr.CodeBadRequest && len(stdErr.Details) == 1 && stdErr.Details[0].Field == "body" {
		stdlog.WithContext(requestContext(c)).Warn("binding error", "error", err.Error())
	}
	Error(c, stdErr)
}
