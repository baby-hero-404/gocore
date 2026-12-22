package stdlog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
)

func TestLevelFor(t *testing.T) {
	tests := []struct {
		err      error
		expected slog.Level
	}{
		{nil, slog.LevelInfo},
		{stderr.New(stderr.CodeOK, "ok"), slog.LevelInfo},
		{stderr.NewBadRequest("invalid body"), slog.LevelWarn},
		{stderr.NewValidation("field required"), slog.LevelWarn},
		{stderr.NewNotFound("user not found"), slog.LevelWarn},
		{stderr.NewUnauthorized("no auth"), slog.LevelWarn},
		{stderr.NewForbidden("access denied"), slog.LevelWarn},
		{stderr.NewConflict("conflict"), slog.LevelWarn},
		{stderr.NewInternal("db error"), slog.LevelError},
		{stderr.NewUnavailable("redis down"), slog.LevelError},
		{errors.New("plain standard error"), slog.LevelError},
	}

	for _, tt := range tests {
		got := LevelFor(tt.err)
		if got != tt.expected {
			t.Errorf("LevelFor(%v) = %v, want %v", tt.err, got, tt.expected)
		}
	}
}

func TestLogger_Redaction(t *testing.T) {
	var buf bytes.Buffer
	logger := New(
		WithOutput(&buf),
		WithJSON(true),
		WithLevel(slog.LevelDebug),
	)

	logger.Info("user login attempt",
		"username", "john_doe",
		"password", "super_secret_123",
		"auth_token", "jwt.token.here",
		"database_dsn", "postgres://user:pass@localhost:5432/db",
	)

	output := buf.String()
	var logMap map[string]any
	if err := json.Unmarshal([]byte(output), &logMap); err != nil {
		t.Fatalf("failed to parse log JSON: %v, raw: %s", err, output)
	}

	if logMap["username"] != "john_doe" {
		t.Errorf("expected username john_doe, got %v", logMap["username"])
	}
	if logMap["password"] != RedactedPlaceholder {
		t.Errorf("expected password to be redacted, got %v", logMap["password"])
	}
	if logMap["auth_token"] != RedactedPlaceholder {
		t.Errorf("expected auth_token to be redacted, got %v", logMap["auth_token"])
	}
	if logMap["database_dsn"] != RedactedPlaceholder {
		t.Errorf("expected database_dsn to be redacted, got %v", logMap["database_dsn"])
	}

	// Also ensure raw secret never appears anywhere in the buffer
	if strings.Contains(output, "super_secret_123") {
		t.Error("raw password leaked in log output")
	}
}

func TestLogger_WithContext(t *testing.T) {
	var buf bytes.Buffer
	logger := New(
		WithOutput(&buf),
		WithJSON(true),
	)

	ctx := context.WithValue(context.Background(), "request_id", "req-12345") //nolint:staticcheck // legacy string keys are intentionally supported
	ctx = context.WithValue(ctx, "trace_id", "trace-67890")                   //nolint:staticcheck // legacy string keys are intentionally supported

	logger.WithContext(ctx).Info("processing transaction", "amount", 100)

	output := buf.String()
	var logMap map[string]any
	if err := json.Unmarshal([]byte(output), &logMap); err != nil {
		t.Fatalf("failed to parse log JSON: %v, raw: %s", err, output)
	}

	if logMap["request_id"] != "req-12345" {
		t.Errorf("expected request_id req-12345, got %v", logMap["request_id"])
	}
	if logMap["trace_id"] != "trace-67890" {
		t.Errorf("expected trace_id trace-67890, got %v", logMap["trace_id"])
	}
	if logMap["amount"] != float64(100) {
		t.Errorf("expected amount 100, got %v", logMap["amount"])
	}
}

func TestLogger_ChainingAndPackageLevel(t *testing.T) {
	var buf bytes.Buffer
	customLogger := New(
		WithOutput(&buf),
		WithJSON(true),
	)
	SetDefault(customLogger)

	With("component", "order_service").Warn("stock low", "item_id", 42)

	output := buf.String()
	var logMap map[string]any
	if err := json.Unmarshal([]byte(output), &logMap); err != nil {
		t.Fatalf("failed to parse log JSON: %v, raw: %s", err, output)
	}

	if logMap["component"] != "order_service" {
		t.Errorf("expected component order_service, got %v", logMap["component"])
	}
	if logMap["level"] != "WARN" {
		t.Errorf("expected level WARN, got %v", logMap["level"])
	}

	// Verify package level Info, Debug, Error
	Info("info msg")
	Debug("debug msg")
	Error("error msg")
	if Get() == nil {
		t.Error("expected non-nil default logger from Get()")
	}
}

func TestIsSensitiveKey(t *testing.T) {
	tests := []struct {
		key  string
		want bool
	}{
		{"password", true}, {"db_passwd", true}, {"Authorization", true}, {"X-Api-Key", true}, {"Set-Cookie", true}, {"x-auth-token", true}, {"api_key", true},
		{"access_token", true}, {"set_cookie", true}, {"cookie", true}, {"bearer", true}, {"jwt", true},
		{"client_credentials", true}, {"private_key", true}, {"dsn", true},
		{"user_id", false}, {"latency", false}, {"path", false}, {"", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if got := IsSensitiveKey(tt.key); got != tt.want {
				t.Errorf("IsSensitiveKey(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestSanitizeAttr_KeepsNumericTokenCounters(t *testing.T) {
	tests := []struct {
		attr slog.Attr
		want bool // redacted
	}{
		{slog.Int("max_tokens", 4096), false},
		{slog.Uint64("tokenCount", 7), false},
		{slog.Float64("tokens_per_second", 1.5), false},
		{slog.String("max_tokens", "4096"), true},
		{slog.String("tokens", "a,b"), true},
		{slog.String("accessToken", "x"), true},
		{slog.Int("password", 1234), true},
		{slog.Int("secret_token", 1234), true},
		{slog.Int("accessToken", 123456), true},
		{slog.Int("token", 987654), true},
		{slog.Uint64("refresh_token", 42), true},
		{slog.Float64("session-token", 42), true},
		{slog.Int("reset_token_code", 1234), true},
		{slog.Int("prompt_tokens", 10), false},
		{slog.Int("total-tokens", 10), false},
	}
	for _, tt := range tests {
		t.Run(tt.attr.String(), func(t *testing.T) {
			if got := SanitizeAttr(nil, tt.attr).Value.String() == RedactedPlaceholder; got != tt.want {
				t.Errorf("redacted = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLogger_RedactsURLsInErrors(t *testing.T) {
	const query = `Get "https://idp.example.com/me?token=hunter2&x=1": dial tcp: refused`
	tests := []struct {
		name string
		attr slog.Attr
		want string
	}{
		{"query in an error string", slog.String("error", query), `https://idp.example.com/me?[REDACTED]`},
		{"error value", slog.Any("cause", fmt.Errorf("wrapped: %w", errors.New(query))), `dial tcp: refused`},
		{"err key", slog.String("err", "see https://h/p?hunter2 now"), "https://h/p?[REDACTED] now"},
		{"fragment", slog.String("error", "https://h/p#hunter2"), "https://h/p#[REDACTED]"},
		{"no path, @ in the query", slog.String("error", "https://api.example.com?email=alice@example.com&token=hunter2"), "https://api.example.com?[REDACTED]"},
		{"no path, @ in the fragment", slog.String("error", "https://h#contact=a@b&secret=hunter2"), "https://h#[REDACTED]"},
		{"@ in the path", slog.String("error", "https://h/@alice?hunter2"), "https://h/@alice?[REDACTED]"},
		{"userinfo and query", slog.String("error", "https://u:hunter2@h?x=a@b"), "https://[REDACTED]@h?[REDACTED]"},
		{"unescaped ? in a password", slog.String("error", "postgres://app:hunter2?x@db/x"), "postgres://[REDACTED]"},
		{"unescaped / in a password", slog.String("error", "postgres://app:hunter2/x@db/x"), "postgres://[REDACTED]"},
		{"unescaped / after digits in a password", slog.String("error", "postgres://app:1234/hunter2@db/x"), "postgres://[REDACTED]"},
		{"unescaped ? after digits in a password", slog.String("error", "postgres://app:1234?hunter2@db/x"), "postgres://[REDACTED]"},
		{"unescaped # after digits in a password", slog.String("error", "postgres://app:1234#hunter2@db/x"), "postgres://[REDACTED]"},
		{"unescaped / first in a password", slog.String("error", "postgres://app:/hunter2@db/x"), "postgres://[REDACTED]"},
		{"port and path", slog.String("error", "https://h:8443/p?hunter2"), "https://h:8443/p?[REDACTED]"},
		{"IPv6 host and port", slog.String("error", "https://[::1]/p?hunter2 https://[::1]:8443/p"), "https://[::1]/p?[REDACTED] https://[::1]:8443/p"},
		{"userinfo", slog.String("error", "dial postgres://app:hunter2@db:5432/x failed"), "postgres://[REDACTED]@db:5432/x failed"},
		{"quotes and spaces inside a quoted URL", slog.String("error", `Get "https://h/p?a='b' c\"hunter2": EOF`), "EOF"},
		{"several URLs", slog.String("error", "https://a/?hunter2 https://b/?hunter2"), "https://b/?[REDACTED]"},
		{"comma-separated", slog.String("error", "https://a/api,https://app:hunter2@b/api"), "https://a/api,https://[REDACTED]@b/api"},
		{"comma-separated without a path", slog.String("error", "https://a,https://app:hunter2@b"), "https://[REDACTED]"},
		{"comma-separated, both with credentials", slog.String("error", "https://app:hunter2@a,https://app:hunter2@b/x"), "https://[REDACTED]@a,https://[REDACTED]@b/x"},
		{"three URLs", slog.String("error", "https://a/x;https://b/y;https://app:hunter2@c/z?hunter2"), "https://a/x;https://b/y;https://[REDACTED]@c/z?[REDACTED]"},
		{"comma-separated, digits before an unescaped ?", slog.String("error", "https://a/x,https://app:12?hunter2@b"), "https://a/x,https://[REDACTED]"},
		{"comma-separated after a port", slog.String("error", "https://a:80/x,https://app:hunter2@b"), "https://[REDACTED]"},
		{"comma-separated after a query", slog.String("error", "https://a/x?y,https://app:hunter2@b"), "https://a/x?[REDACTED]"},
		{"comma-separated, credentials without a host", slog.String("error", "https://app:hunter2,https://b/y"), "https://[REDACTED],https://b/y"},
		{"comma-separated, unescaped / and no host", slog.String("error", "https://app:pa/hunter2,https://b/y"), "https://[REDACTED]"},
		{"comma-separated ports", slog.String("error", "https://a:80,https://b:81/x?hunter2"), "https://a:80,https://b:81/x?[REDACTED]"},
		{"URL in a path", slog.String("error", `Get "https://a/fetch/https://app:hunter2@b/x": EOF`), `"https://a/fetch/https://[REDACTED]@b/x": EOF`},
		{"inside a group", slog.Group("g", slog.String("error", query)), "?[REDACTED]"},
		{"no URL", slog.String("error", "what? a@b"), "what? a@b"},
		{"other keys are kept", slog.String("link", "https://h/p?page=2"), "https://h/p?page=2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			New(WithOutput(&buf), WithJSON(false)).Error("m", tt.attr)
			got := strings.ReplaceAll(buf.String(), `\"`, `"`)
			if strings.Contains(got, "hunter2") || !strings.Contains(got, tt.want) {
				t.Errorf("got %s, want %q and no secret", got, tt.want)
			}
		})
	}
}

type valuer struct{ value slog.Value }

func (v valuer) LogValue() slog.Value { return v.value }

// plainHandler records attributes as given, like a custom handler that does no redaction of its own.
type plainHandler struct {
	slog.Handler
	got *[]slog.Attr
}

func (plainHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h plainHandler) WithGroup(string) slog.Handler { return h }

func (h plainHandler) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool { *h.got = append(*h.got, a); return true })
	return nil
}

func TestLogger_RedactsLogValuersForCustomHandlers(t *testing.T) {
	tests := []struct {
		name string
		attr slog.Attr
		want string
	}{
		{"resolves to an error", slog.Any("cause", valuer{slog.AnyValue(errors.New("https://h/p?hunter2"))}), "https://h/p?[REDACTED]"},
		{"resolves to a string", slog.Any("error", valuer{slog.StringValue("https://h/p?hunter2")}), "https://h/p?[REDACTED]"},
		{"resolves to a group", slog.Any("user", valuer{slog.GroupValue(slog.String("password", "hunter2"))}), "[password=[REDACTED]]"},
		{"group under a sensitive key", slog.Any("access_token", valuer{slog.GroupValue(slog.String("value", "hunter2"))}), "[value=[REDACTED]]"},
		{"plain group under a sensitive key", slog.Group("access_token", slog.String("value", "hunter2")), "[value=[REDACTED]]"},
		{"nested group under a sensitive key", slog.Group("credential", slog.Group("a", slog.Int("pin", 1234))), "[a=[pin=[REDACTED]]]"},
		{"token counters under a sensitive key", slog.Group("token_usage", slog.Int("input_tokens", 5), slog.Int("code", 1234)), "[input_tokens=5 code=[REDACTED]]"},
		{"resolves to a token counter", slog.Any("max_tokens", valuer{slog.IntValue(5)}), "5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []slog.Attr
			New(WithHandler(plainHandler{slog.DiscardHandler, &got})).Slog().Handler().
				Handle(context.Background(), recordWith(tt.attr)) //nolint:errcheck // the test handler returns nil
			if len(got) != 1 || got[0].Value.String() != tt.want {
				t.Errorf("got %v, want %s", got, tt.want)
			}
		})
	}
}

func recordWith(a slog.Attr) slog.Record {
	r := slog.NewRecord(time.Time{}, slog.LevelInfo, "m", 0)
	r.AddAttrs(a)
	return r
}

func TestLogger_RedactsGroupsUnderSensitiveKeys(t *testing.T) {
	group := valuer{slog.GroupValue(slog.String("value", "hunter2"))}
	for name, log := range map[string]func(Logger){
		"record": func(l Logger) { l.Info("m", "access_token", group) },
		"with":   func(l Logger) { l.With("access_token", group).Info("m") },
	} {
		var buf bytes.Buffer
		log(New(WithOutput(&buf)))
		if !strings.Contains(buf.String(), `"access_token":{"value":"[REDACTED]"}`) {
			t.Errorf("%s: got %s", name, buf.String())
		}
	}
}

// SanitizeAttr is also used without New, as the ReplaceAttr of a standard handler.
func TestSanitizeAttr_AsReplaceAttr(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: SanitizeAttr}))
	l.Info("m", slog.Group("access_token", slog.String("value", "hunter2"), slog.Int("max_tokens", 5), slog.Group("in", slog.Int("pin", 1234))),
		slog.Group("user", slog.String("name", "ann")))
	want := `"access_token":{"value":"[REDACTED]","max_tokens":5,"in":{"pin":"[REDACTED]"}},"user":{"name":"ann"}`
	if !strings.Contains(buf.String(), want) {
		t.Errorf("got %s, want %s", buf.String(), want)
	}
}

func TestLogger_RedactsInsideWithGroup(t *testing.T) {
	var plain []slog.Attr
	var buf bytes.Buffer
	for name, l := range map[string]*slog.Logger{
		"default handler": New(WithOutput(&buf)).Slog(),
		"custom handler":  New(WithHandler(plainHandler{slog.DiscardHandler, &plain})).Slog(),
	} {
		buf.Reset()
		plain = nil
		l.WithGroup("access_token").WithGroup("in").Info("m", "value", "hunter2")
		if got := buf.String() + fmt.Sprint(plain); strings.Contains(got, "hunter2") || !strings.Contains(got, RedactedPlaceholder) {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

func TestRedactingHandler_EmptyGroupIsTheReceiver(t *testing.T) {
	h := NewRedactingHandler(slog.DiscardHandler)
	if got := h.WithGroup(""); got != slog.Handler(h) {
		t.Errorf("got %v, want the receiver", got)
	}
}
