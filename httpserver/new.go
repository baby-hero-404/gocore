package httpserver

import (
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/gin-gonic/gin"
)

type serverImpl struct {
	engine     *gin.Engine
	httpServer *http.Server
	listener   net.Listener // optional, see WithListener
	cfg        Config
}

// New initializes a Server with a Gin engine and the standard middleware: request ID, request logging
// and recovery, plus CORS when cfg.AllowOrigins is set. It fails when cfg.Host is neither an IP address nor
// a host name, cfg.Port is not a TCP port or cfg.TrustedProxies contains an invalid address, and reports
// all of them at once. It does not look the host up; Start does.
//
// Gin's redirects to a similar route (/path/ or /PATH to /path) are off; such a request is a 404.
func New(cfg Config, opts ...Option) (Server, error) {
	cfg.applyDefaults()

	var invalid []stderr.FieldError
	if !validHost(cfg.Host) {
		invalid = append(invalid, stderr.FieldError{Field: "host", Message: "must be an IP address without brackets or port, or a host name"})
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		invalid = append(invalid, stderr.FieldError{Field: "port", Message: "must be between 1 and 65535, or 0 for the default"})
	}

	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	engine := gin.New()
	// Gin answers these redirects before any middleware runs, so they would have no request ID or log
	// line, and in debug mode Gin prints their full URL with the query.
	engine.RedirectTrailingSlash = false
	engine.RedirectFixedPath = false
	// Gin trusts every proxy by default, which lets any client choose its logged address.
	// It also trusts every Unix socket connection whatever the list says, so without a list the
	// forwarding headers are switched off altogether.
	engine.ForwardedByClientIP = len(cfg.TrustedProxies) > 0
	err := engine.SetTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		invalid = append(invalid, stderr.FieldError{Field: "trusted_proxies", Message: "must be IP addresses or CIDR ranges"})
	}
	if len(invalid) > 0 {
		messages := make([]string, len(invalid))
		for i, f := range invalid {
			messages[i] = f.Field + " " + f.Message
		}
		return nil, stderr.NewValidation("http server configuration invalid: "+strings.Join(messages, "; "), invalid...).WithCause(err)
	}

	var logOpts []LoggerOption
	if cfg.LogQuery {
		logOpts = append(logOpts, WithQuery())
	}

	engine.Use(RequestIDMiddleware())
	if o.errorWriter != nil {
		engine.Use(ErrorWriterMiddleware(o.errorWriter))
	}
	// The logger is outside recovery so it sees the 500 of a panicking request.
	engine.Use(RequestLoggerMiddleware(logOpts...))
	engine.Use(RecoveryMiddleware())
	if len(cfg.AllowOrigins) > 0 {
		engine.Use(CORSMiddleware(cfg))
	}
	engine.Use(o.middlewares...)

	return &serverImpl{
		engine:   engine,
		cfg:      cfg,
		listener: o.listener,
		httpServer: &http.Server{
			Addr:              net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
			Handler:           engine,
			ReadHeaderTimeout: cfg.ReadHeaderTimeout,
			ReadTimeout:       cfg.ReadTimeout,
			WriteTimeout:      cfg.WriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
		},
	}, nil
}

// validHost reports whether host can be bound as far as its syntax tells: empty, an IP address, or a host
// name (letters, digits, "-" and "_" in labels of up to 63 characters) whose last label is not a number,
// which would be a mistyped IPv4 address.
func validHost(host string) bool {
	if host == "" {
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		// An IPv6 zone may be any text, also a bracket that breaks the joined address.
		_, _, err = net.SplitHostPort(net.JoinHostPort(host, "0"))
		return err == nil
	}
	name := strings.TrimSuffix(host, ".")
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return len(name) <= 253 && strings.Trim(labels[len(labels)-1], "0123456789") != ""
}

var hostLabel = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?$`)

// Engine exposes the underlying *gin.Engine for registering routes and middleware.
func (s *serverImpl) Engine() *gin.Engine {
	return s.engine
}
