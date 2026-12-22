package iam

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestJWTValidator_UserIDForms(t *testing.T) {
	num := func(s string) json.Number { return json.Number(s) }
	tests := []struct {
		name   string
		cfg    JWTConfig
		claims jwt.MapClaims
		wantID string // "" = rejected
	}{
		{"largest exact float", JWTConfig{}, jwt.MapClaims{"sub": num("9007199254740992")}, "9007199254740992"},
		{"next integer stays distinct", JWTConfig{}, jwt.MapClaims{"sub": num("9007199254740993")}, "9007199254740993"},
		{"beyond uint64", JWTConfig{}, jwt.MapClaims{"sub": num("123456789012345678901234567890")}, "123456789012345678901234567890"},
		{"configured claim", JWTConfig{IDClaim: "uid"}, jwt.MapClaims{"uid": num("9007199254740993")}, "9007199254740993"},
		{"numeric id fallback", JWTConfig{}, jwt.MapClaims{"id": num("42")}, "42"},
		{"sub wins over id", JWTConfig{}, jwt.MapClaims{"sub": num("42"), "id": "other"}, "42"},
		{"fraction falls back to id", JWTConfig{}, jwt.MapClaims{"sub": num("1.5"), "id": "u1"}, "u1"},
		{"blank falls back to id", JWTConfig{}, jwt.MapClaims{"sub": " ", "id": num("42")}, "42"},
		{"wrong type falls back to id", JWTConfig{}, jwt.MapClaims{"sub": true, "id": "u1"}, "u1"},
		{"configured claim never falls back", JWTConfig{IDClaim: "uid"}, jwt.MapClaims{"uid": num("1.5"), "sub": "u1", "id": "u1"}, ""},
		{"string is kept as is", JWTConfig{}, jwt.MapClaims{"sub": "007"}, "007"},
		{"fraction", JWTConfig{}, jwt.MapClaims{"sub": num("1.5")}, ""},
		{"exponent", JWTConfig{}, jwt.MapClaims{"sub": num("1e3")}, ""},
		{"blank string", JWTConfig{}, jwt.MapClaims{"sub": "  "}, ""},
		{"null", JWTConfig{}, jwt.MapClaims{"sub": nil}, ""},
		{"object", JWTConfig{IDClaim: "uid"}, jwt.MapClaims{"uid": map[string]any{"v": 1}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.Secret = claimsTestSecret
			id, err := mustValidator(t, tt.cfg).Validate(context.Background(), tokenWith(t, tt.claims))
			if tt.wantID == "" {
				unauthorized(t, err)
				return
			}
			if err != nil || id.ID != tt.wantID {
				t.Fatalf("ID = %q, err = %v, want %q", id.ID, err, tt.wantID)
			}
		})
	}
}

// Consumers type-assert numeric metadata as float64, so exact ids must not change its types.
func TestJWTValidator_MetadataKeepsFloat64(t *testing.T) {
	v := mustValidator(t, JWTConfig{Secret: claimsTestSecret})
	id, err := v.Validate(context.Background(), tokenWith(t, jwt.MapClaims{"sub": 42, "level": 7}))
	if err != nil {
		t.Fatal(err)
	}
	if level, ok := id.Metadata["level"].(float64); !ok || level != 7 {
		t.Errorf("level = %#v, want float64(7)", id.Metadata["level"])
	}
}

func TestUserID_NotAnObject(t *testing.T) {
	if id := userID([]byte(`["u1"]`), "sub"); id != "" {
		t.Errorf("id = %q, want none", id)
	}
}

// iat is informational (RFC 7519 gives it no rejection rule): only exp and nbf are checked, with ClockSkew.
func TestJWTValidator_TimeClaims(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) int64 { return now.Add(d).Unix() }
	tests := []struct {
		name   string
		claims jwt.MapClaims
		ok     bool
	}{
		{"iat in the future is accepted", jwt.MapClaims{"iat": at(time.Hour)}, true},
		{"exp within the skew", jwt.MapClaims{"exp": at(-30 * time.Second)}, true},
		{"exp beyond the skew", jwt.MapClaims{"exp": at(-2 * time.Minute)}, false},
		{"nbf within the skew", jwt.MapClaims{"nbf": at(30 * time.Second)}, true},
		{"nbf beyond the skew", jwt.MapClaims{"nbf": at(2 * time.Minute)}, false},
	}
	v := mustValidator(t, JWTConfig{Secret: claimsTestSecret, ClockSkew: time.Minute})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.claims["sub"] = "u1"
			_, err := v.Validate(context.Background(), tokenWith(t, tt.claims))
			if (err == nil) != tt.ok {
				t.Errorf("err = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}
