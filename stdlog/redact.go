package stdlog

import (
	"context"
	"log/slog"
	"slices"
	"strings"
)

// RedactedPlaceholder replaces the value of sensitive log attributes.
const RedactedPlaceholder = "[REDACTED]"

var defaultSensitiveKeywords = []string{
	"password",
	"token",
	"secret",
	"authorization",
	"dsn",
	"api_key",
	"apikey",
	"access_token",
	"refresh_token",
	"private_key",
	"passwd",
	"credential",
	"cookie",
	"bearer",
	"jwt",
	"session_token",
}

// IsSensitiveKey returns true if the key contains any sensitive keyword.
func IsSensitiveKey(key string) bool {
	lower := strings.ReplaceAll(strings.ToLower(key), "-", "_") // header style keys: X-Api-Key
	for _, kw := range defaultSensitiveKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// isTokenCount reports whether a is a number under one of the well-known token counter names, in snake,
// kebab or camel case. Other keys containing "token" stay redacted whatever their type, because a
// credential such as a one-time code can be numeric too.
func isTokenCount(a slog.Attr) bool {
	switch a.Value.Kind() {
	case slog.KindInt64, slog.KindUint64, slog.KindFloat64:
	default:
		return false
	}
	switch strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(a.Key)) {
	case "maxtokens", "maxinputtokens", "maxoutputtokens", "maxcompletiontokens",
		"inputtokens", "outputtokens", "prompttokens", "completiontokens", "reasoningtokens",
		"cachedtokens", "cachereadinputtokens", "cachecreationinputtokens",
		"totaltokens", "tokencount", "tokensused", "tokenlimit", "tokenspersecond":
		return true
	default:
		return false
	}
}

// SanitizeAttr inspects an attribute and replaces its value with [REDACTED] if the key is sensitive.
// The same goes for any key inside a sensitive group: groups are the names of the groups around a, as slog
// passes them to HandlerOptions.ReplaceAttr. Numbers under a well-known token counter name such as
// max_tokens are always kept.
// URLs in errors lose their credentials and query, see redactErrorURLs.
func SanitizeAttr(groups []string, a slog.Attr) slog.Attr {
	if a.Value.Kind() == slog.KindGroup {
		return a
	}

	if (IsSensitiveKey(a.Key) || slices.ContainsFunc(groups, IsSensitiveKey)) && !isTokenCount(a) {
		return slog.String(a.Key, RedactedPlaceholder)
	}

	return redactErrorURLs(a)
}

// RedactingHandler wraps an existing slog.Handler to automatically sanitize attributes.
type RedactingHandler struct {
	inner  slog.Handler
	groups []string // opened with WithGroup
}

// NewRedactingHandler creates a new RedactingHandler wrapping inner.
func NewRedactingHandler(inner slog.Handler) *RedactingHandler {
	return &RedactingHandler{inner: inner}
}

// Enabled reports whether the wrapped handler handles level.
func (h *RedactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

// Handle redacts sensitive attributes, then forwards the record to the wrapped handler.
func (h *RedactingHandler) Handle(ctx context.Context, r slog.Record) error {
	newRecord := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)

	r.Attrs(func(a slog.Attr) bool {
		newRecord.AddAttrs(sanitizeAttrRecursive(h.groups, a))
		return true
	})

	return h.inner.Handle(ctx, newRecord)
}

// WithAttrs returns a handler whose attributes are redacted like record attributes.
func (h *RedactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	sanitized := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		sanitized[i] = sanitizeAttrRecursive(h.groups, a)
	}
	return &RedactingHandler{inner: h.inner.WithAttrs(sanitized), groups: h.groups}
}

// WithGroup returns a handler with the given group name applied. Under a sensitive name every later
// attribute is redacted, like the members of a slog.Group.
func (h *RedactingHandler) WithGroup(name string) slog.Handler {
	if name == "" { // required by slog.Handler
		return h
	}
	return &RedactingHandler{inner: h.inner.WithGroup(name), groups: append(slices.Clone(h.groups), name)}
}

// sanitizeAttrRecursive applies SanitizeAttr to a or, for a group, to its members.
func sanitizeAttrRecursive(groups []string, a slog.Attr) slog.Attr {
	a.Value = a.Value.Resolve() // a slog.LogValuer may hide a group, an error or a string
	if a.Value.Kind() == slog.KindGroup {
		groups = append(slices.Clone(groups), a.Key)
		groupAttrs := a.Value.Group()
		sanitizedGroup := make([]any, len(groupAttrs))
		for i, ga := range groupAttrs {
			sanitizedGroup[i] = sanitizeAttrRecursive(groups, ga)
		}
		return slog.Group(a.Key, sanitizedGroup...)
	}

	return SanitizeAttr(groups, a)
}
