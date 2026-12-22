package iam

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/golang-jwt/jwt/v5"
)

// JWTConfig defines verification parameters for JWTs.
type JWTConfig struct {
	Secret        string        `mapstructure:"secret" json:"-"`
	SigningMethod string        `mapstructure:"signing_method" json:"signing_method"` // default "HS256"
	Issuer        string        `mapstructure:"issuer" json:"issuer"`
	Audience      string        `mapstructure:"audience" json:"audience"`
	ClockSkew     time.Duration `mapstructure:"clock_skew" json:"clock_skew"` // leeway for exp and nbf

	// IDClaim and RolesClaim must name different claims, and not one with a fixed meaning (iss, aud, exp,
	// nbf, iat, typ): JWTSigner would overwrite it, giving every user the same id.

	// IDClaim names the claim holding the user id. Empty keeps the default lookup: "sub", then "id".
	// The id is a non-blank string or an integer, which is kept digit for digit; a claim of any other
	// form (such as 1.5 or 1e3) counts as missing.
	IDClaim string `mapstructure:"id_claim" json:"id_claim"`
	// RolesClaim names the claim holding roles (a list of strings or a single string). Empty keeps
	// the default lookup: "roles", then "role".
	RolesClaim string `mapstructure:"roles_claim" json:"roles_claim"`
	// TokenType, when set, makes JWTSigner write it as the "typ" claim and JWTValidator reject
	// tokens whose "typ" differs. Set it on every signer and validator of a service that issues
	// more than one kind of token (for example access and refresh), otherwise they are
	// interchangeable.
	TokenType string `mapstructure:"token_type" json:"token_type"`
}

// Claims read when IDClaim or RolesClaim is empty, in order.
var (
	defaultIDClaims    = []string{"sub", "id"}
	defaultRolesClaims = []string{"roles", "role"}
)

// DefaultJWTConfig returns conservative default settings for JWT validation.
func DefaultJWTConfig() JWTConfig {
	return JWTConfig{
		SigningMethod: "HS256",
		ClockSkew:     5 * time.Second,
	}
}

// JWTValidator validates HMAC-signed JWTs with golang-jwt/jwt/v5.
type JWTValidator struct {
	keyFunc jwt.Keyfunc
	parser  *jwt.Parser
	cfg     JWTConfig
}

// NewJWTValidator creates a JWTValidator for HMAC-signed tokens. It fails on an empty secret, a
// SigningMethod other than HS256, HS384 or HS512 (empty means HS256), or conflicting claim names. Tokens must be signed with that
// method and carry "exp"; Issuer and Audience are enforced when set, and ClockSkew is the leeway for
// the exp and nbf checks. A future "iat" is not a reason to reject a token.
func NewJWTValidator(cfg JWTConfig) (*JWTValidator, error) {
	method, err := hmacMethod(cfg)
	if err != nil {
		return nil, err
	}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{method.Alg()}),
		jwt.WithExpirationRequired(),
	}
	if cfg.Issuer != "" {
		opts = append(opts, jwt.WithIssuer(cfg.Issuer))
	}
	if cfg.Audience != "" {
		opts = append(opts, jwt.WithAudience(cfg.Audience))
	}
	if cfg.ClockSkew > 0 {
		opts = append(opts, jwt.WithLeeway(cfg.ClockSkew))
	}

	return &JWTValidator{
		cfg:     cfg,
		parser:  jwt.NewParser(opts...),
		keyFunc: func(*jwt.Token) (any, error) { return []byte(cfg.Secret), nil },
	}, nil
}

// hmacMethod checks the settings shared by JWTValidator and JWTSigner and returns the signing method.
func hmacMethod(cfg JWTConfig) (*jwt.SigningMethodHMAC, error) {
	if strings.TrimSpace(cfg.Secret) == "" {
		return nil, stderr.NewInternal("jwt: secret is required")
	}
	if err := checkClaimNames(cfg); err != nil {
		return nil, err
	}
	name := cfg.SigningMethod
	if name == "" {
		name = "HS256"
	}
	method, ok := jwt.GetSigningMethod(name).(*jwt.SigningMethodHMAC)
	if !ok {
		return nil, stderr.NewInternal("jwt: unsupported signing method " + name)
	}
	return method, nil
}

// checkClaimNames rejects names under which the user id or the roles would be read from a claim that holds
// something else. A claim used for both would make a user whose id is "admin" an admin.
func checkClaimNames(cfg JWTConfig) error {
	idClaims, rolesClaims := []string{cfg.IDClaim}, []string{cfg.RolesClaim}
	if cfg.IDClaim == "" {
		idClaims = defaultIDClaims
	}
	if cfg.RolesClaim == "" {
		rolesClaims = defaultRolesClaims
	}
	for _, name := range slices.Concat(idClaims, rolesClaims) {
		if name != strings.TrimSpace(name) {
			return stderr.NewInternal("jwt: a claim name is blank or has white space around it")
		}
		switch name {
		case "iss", "aud", "exp", "nbf", "iat", "typ":
			return stderr.NewInternal("jwt: claim " + name + " has a fixed meaning and cannot hold the user id or roles")
		}
	}
	for _, name := range rolesClaims {
		if name == "sub" || slices.Contains(idClaims, name) { // the signer always writes the user id to "sub"
			return stderr.NewInternal("jwt: claim " + name + " cannot hold both the user id and the roles")
		}
	}
	return nil
}

// Validate parses and validates a raw JWT string into an Identity.
func (v *JWTValidator) Validate(ctx context.Context, tokenStr string) (Identity, error) {
	if strings.TrimSpace(tokenStr) == "" {
		return Identity{}, stderr.NewUnauthorized("missing authentication token").WithKey(KeyUnauthenticated)
	}

	claims := jwt.MapClaims{}
	token, err := v.parser.ParseWithClaims(tokenStr, claims, v.keyFunc)
	if err != nil || !token.Valid {
		return Identity{}, stderr.NewUnauthorized("invalid or expired token").WithKey(KeyUnauthenticated).WithCause(err)
	}

	if v.cfg.TokenType != "" {
		if typ, _ := claims["typ"].(string); typ != v.cfg.TokenType {
			return Identity{}, stderr.NewUnauthorized("invalid token type").WithKey(KeyUnauthenticated)
		}
	}

	subject := v.subject(token)
	if subject == "" {
		// A correctly signed token without a user id must not become an identity with an empty id.
		return Identity{}, stderr.NewUnauthorized("token has no user id").WithKey(KeyUnauthenticated)
	}

	var email string
	if emailVal, ok := claims["email"].(string); ok {
		email = emailVal
	}

	return Identity{
		ID:       subject,
		Email:    email,
		Roles:    v.roles(claims),
		Metadata: claims,
	}, nil
}

// subject returns the user id from IDClaim, or from "sub" then "id" when IDClaim is empty.
// It reads the token's payload because the parsed claims hold numbers as float64, which rounds large ids.
func (v *JWTValidator) subject(token *jwt.Token) string {
	_, rest, _ := strings.Cut(token.Raw, ".")
	segment, _, _ := strings.Cut(rest, ".")
	payload, _ := v.parser.DecodeSegment(segment) // the parser already decoded it once; on failure there is no id
	if v.cfg.IDClaim != "" {
		return userID(payload, v.cfg.IDClaim)
	}
	return userID(payload, defaultIDClaims...)
}

// roles returns the roles from RolesClaim, or from "roles" then "role" when RolesClaim is empty.
func (v *JWTValidator) roles(claims jwt.MapClaims) []string {
	if v.cfg.RolesClaim != "" {
		return claimStrings(claims[v.cfg.RolesClaim])
	}
	for _, name := range defaultRolesClaims {
		if r := claimStrings(claims[name]); r != nil {
			return r
		}
	}
	return nil
}

// claimStrings reads a list of strings or a single string claim, ignoring non-string entries.
func claimStrings(v any) []string {
	switch t := v.(type) {
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
