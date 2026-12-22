package stdlog

import (
	"log/slog"
	"regexp"
	"strings"
)

// urlPattern finds URLs in error text. A URL in double quotes, as url.Error prints it, extends to the
// closing quote because it may contain spaces; any other ends at white space or a quote.
var urlPattern = regexp.MustCompile(`"[A-Za-z][A-Za-z0-9+.-]*://(?:[^"\\]|\\.)*"|[A-Za-z][A-Za-z0-9+.-]*://[^\s"]+`)

// redactErrorURLs removes the credentials and the query of every URL in an error: any attribute holding
// an error value, or a string under "error" or "err". Both parts often carry tokens or passwords.
func redactErrorURLs(a slog.Attr) (out slog.Attr) {
	out = a
	defer func() { _ = recover() }() // a broken Error method must not break logging; slog reports it itself

	var text string
	switch a.Value.Kind() {
	case slog.KindString:
		if key := strings.ToLower(a.Key); key != "error" && key != "err" {
			return a
		}
		text = a.Value.String()
	case slog.KindAny:
		err, ok := a.Value.Any().(error)
		if !ok {
			return a
		}
		text = err.Error()
	default:
		return a
	}
	if redacted := urlPattern.ReplaceAllStringFunc(text, redactURL); redacted != text {
		return slog.String(a.Key, redacted)
	}
	return a
}

// schemePattern finds the start of a URL.
var schemePattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://`)

func redactURL(match string) string {
	inner := strings.Trim(match, `"`)
	quote := ""
	if len(inner) != len(match) {
		quote = `"`
	}
	return quote + redactBareURL(inner) + quote
}

// redactBareURL redacts a URL and any that follow it without white space, as in "https://a/x,https://b/y".
func redactBareURL(url string) string {
	scheme, rest, _ := strings.Cut(url, "://")
	authority, tail := rest, ""
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority, tail = rest[:i], rest[i:]
	}
	if !strings.Contains(authority, "@") && mayHoldPassword(authority, tail) {
		// "user:pa/ss@host": an unescaped delimiter in the password, so nothing here is safe to keep.
		return scheme + "://" + RedactedPlaceholder
	}

	end := strings.IndexAny(rest, "?#") // what follows is dropped, including any other URL
	if end < 0 {
		end = len(rest)
	}
	if next := schemePattern.FindStringIndex(rest[:end]); next != nil {
		first := rest[:next[0]]
		host := strings.TrimRight(first, ",;|")
		if i := strings.IndexByte(host, '/'); i >= 0 {
			host = host[:i]
		}
		if !strings.Contains(host, "@") && mayHoldPassword(host, "") {
			// "user:password," without a host. The check above saw the colon of the next scheme instead.
			return scheme + "://" + RedactedPlaceholder + first[len(strings.TrimRight(first, ",;|")):] + redactBareURL(rest[next[0]:])
		}
		return redactUserinfo(scheme, first) + redactBareURL(rest[next[0]:])
	}
	if end+1 < len(rest) {
		rest = rest[:end+1] + RedactedPlaceholder
	}
	return redactUserinfo(scheme, rest)
}

// redactUserinfo joins scheme and rest, replacing the credentials before the host.
func redactUserinfo(scheme, rest string) string {
	authority, tail := rest, ""
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority, tail = rest[:i], rest[i:]
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = RedactedPlaceholder + authority[at:]
	}
	return scheme + "://" + authority + tail
}

// mayHoldPassword reports whether authority, which has no "@", may be a user and the start of a password
// instead of a host and port: what follows the colon is not a port, or an "@" comes later. The second
// also matches "https://host:8443/@name", which looks the same as "user:1234/rest@host".
func mayHoldPassword(authority, tail string) bool {
	colon := strings.LastIndex(authority, ":")
	if colon < 0 || strings.HasSuffix(authority, "]") { // no port; "[::1]" is an IPv6 address
		return false
	}
	return strings.Contains(tail, "@") || strings.Trim(authority[colon+1:], "0123456789") != ""
}
