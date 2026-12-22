package httpserver

import "time"

// Config defines HTTP server parameters.
type Config struct {
	// Host is the address to bind: an IP address such as "127.0.0.1" or "::1" (no brackets), or a host
	// name. Empty listens on every interface.
	Host string `mapstructure:"host" json:"host"`
	// Port is the TCP port, 1 to 65535. Zero means 8080.
	Port int `mapstructure:"port" json:"port"`
	// ReadHeaderTimeout bounds reading the request headers. Keep it short even when ReadTimeout is
	// raised for large uploads, so slow clients cannot hold connections open.
	ReadHeaderTimeout time.Duration `mapstructure:"read_header_timeout" json:"read_header_timeout"`
	ReadTimeout       time.Duration `mapstructure:"read_timeout" json:"read_timeout"`
	WriteTimeout      time.Duration `mapstructure:"write_timeout" json:"write_timeout"`
	IdleTimeout       time.Duration `mapstructure:"idle_timeout" json:"idle_timeout"`
	ShutdownTimeout   time.Duration `mapstructure:"shutdown_timeout" json:"shutdown_timeout"` // grace period for in-flight requests once Start's ctx is cancelled
	// TrustedProxies lists the proxy IPs or CIDRs whose X-Forwarded-For and X-Real-IP headers are
	// believed when resolving the client IP. Empty trusts none and uses the connection's address.
	// A Unix socket peer has no IP to compare, so there a non-empty list trusts every connection and only
	// says which addresses in X-Forwarded-For are proxies. Set the list here: with an empty one New turns
	// Gin's ForwardedByClientIP off, so Engine().SetTrustedProxies alone has no effect.
	TrustedProxies []string `mapstructure:"trusted_proxies" json:"trusted_proxies"`
	// LogQuery adds the raw query string to request logs. Query strings often carry personal data.
	LogQuery bool `mapstructure:"log_query" json:"log_query"`
	// AllowOrigins lists the origins allowed to call the API from a browser. Empty disables CORS, so
	// browsers only allow same-origin calls; "*" allows any origin without credentials.
	AllowOrigins     []string `mapstructure:"allow_origins" json:"allow_origins"`
	AllowMethods     []string `mapstructure:"allow_methods" json:"allow_methods"`
	AllowHeaders     []string `mapstructure:"allow_headers" json:"allow_headers"`
	AllowCredentials bool     `mapstructure:"allow_credentials" json:"allow_credentials"`
}

// DefaultConfig returns safe production defaults for HTTP server.
func DefaultConfig() Config {
	return Config{
		Port:              8080,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		ShutdownTimeout:   10 * time.Second,
		AllowMethods:      []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:      []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Request-ID", "X-Guest-ID"},
		AllowCredentials:  false,
	}
}

func (c *Config) applyDefaults() {
	def := DefaultConfig()
	if c.Port == 0 {
		c.Port = def.Port
	}
	if c.ReadHeaderTimeout <= 0 {
		c.ReadHeaderTimeout = def.ReadHeaderTimeout
	}
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = def.ReadTimeout
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = def.WriteTimeout
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = def.IdleTimeout
	}
	if c.ShutdownTimeout <= 0 {
		c.ShutdownTimeout = def.ShutdownTimeout
	}
	if len(c.AllowMethods) == 0 {
		c.AllowMethods = def.AllowMethods
	}
	if len(c.AllowHeaders) == 0 {
		c.AllowHeaders = def.AllowHeaders
	}
}
