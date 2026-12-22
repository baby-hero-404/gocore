package httpserver

import (
	"net"

	"github.com/baby-hero-404/gocore/stdres"
	"github.com/gin-gonic/gin"
)

// Option configures Server initialization.
type Option func(*options)

type options struct {
	middlewares []gin.HandlerFunc
	listener    net.Listener
	errorWriter stdres.ErrorWriter
}

// WithMiddlewares appends additional Gin middlewares.
func WithMiddlewares(m ...gin.HandlerFunc) Option {
	return func(o *options) {
		o.middlewares = append(o.middlewares, m...)
	}
}

// WithListener serves on ln instead of opening Config.Host and Config.Port, for example an IPv4-only
// or Unix socket, one inherited from systemd, or a port chosen by the system. Start closes it.
func WithListener(ln net.Listener) Option {
	return func(o *options) {
		o.listener = ln
	}
}

// WithErrorWriter answers every error (panics, stdgin.Error, iamgin) with write instead of the
// standard envelope, for APIs with their own error contract.
func WithErrorWriter(write stdres.ErrorWriter) Option {
	return func(o *options) {
		o.errorWriter = write
	}
}
