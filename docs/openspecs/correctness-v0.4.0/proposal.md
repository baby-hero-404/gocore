# Proposal: gocore v0.4.0 correctness and safe defaults

Status: approved by the owner on 2026-12-22 (scope below).

## Problem

A review of v0.3.2 reproduced these defects:

1. `iam.NewJWTValidator` accepts an empty secret (anyone can sign a token), tokens without `exp`, and tokens without a user id.
2. `httpserver.New` answers every origin with CORS `*`, and trusts `X-Forwarded-For` from any client, so the logged IP can be forged.
3. The cause of a 5xx `*stderr.Error` is neither sent to the client nor logged.
4. `stderr.Wrap` without a message exposes the raw cause to clients; `Wrap(code, nil)` returned as `error` is not `nil`.
5. `WithDetails`, `WithKey` and `WithCause` modify the receiver, so a shared error value collects data from other requests.
6. The Gin `RecoveryMiddleware` appends an error body to a response that has already started.

It also cannot be used without workarounds when a service binds one address, has its own error format, must keep query
strings out of logs, or needs configuration errors that name the environment variable.

## Decisions

- **Safe by default.** CORS is off until origins are configured. No proxy is trusted until listed. Query strings are not logged unless enabled.
- **Constructors report bad configuration.** `iam.NewJWTValidator` and `httpserver.New` return an error for every setting that can be
  checked without I/O, such as a port outside 1-65535. Failures that need I/O, such as a port in use, stay with `Start`.
- **One hook for the error format, in `stdres`.** An `ErrorWriter` in the request context is used by `stdres.WriteError` and `stdgin.Error`,
  so recovery, `iamgin`, `iamhttp` and handlers share it on Gin and `net/http`. A Gin-only recovery option was rejected: `iamgin` would keep the envelope.
- **`stderr.Wrap(code, err, message) error`.** Returning `error` removes the typed-nil trap. Use `New(...).WithCause(err)` to chain.
- **SQLSTATE through an interface.** `database` reads `SQLState() string` from the error, so the core package still imports no driver.
- **Numbers under known token counter names are logged.** Every other key containing `token` stays redacted whatever its type, because a
  credential can be numeric. Matching whole words was rejected because it would stop redacting `tokens` or `accessToken`.
- **User ids are non-blank strings or integers, kept exactly.** `Identity.Metadata` keeps `float64` numbers so existing type assertions work.
- **Configuration errors never carry values.** Decoder and parser errors are dropped rather than filtered.
- **The request logger runs outside recovery**, so every request has one log line.
- **Gin's redirects to a similar route are off** (trailing slash, case), because they answer before any middleware and print the query in debug mode.
- **Numbers must fit their field.** `env` rejects them before conversion, so bounds always check the configured value.
- **URLs inside logged errors lose their credentials and query.** Error text is otherwise logged as is: dropping causes would make 5xx
  errors impossible to diagnose. Other secrets in free text are the caller's responsibility.
- **An aborted response is always visible to the client** where the transport allows it: closed connection on HTTP/1.x, stream reset on HTTP/2.
- **Lost connections are recognised by error type and text together**, because the core may not import drivers and the sentinels are plain errors.
- **`iat` is not validated.** RFC 7519 defines no rejection rule for it, and rejecting would fail tokens from a server whose clock runs ahead.

Acceptance cases for the boundaries are in [specs.md](specs.md).

Breaking changes ship as a minor version because gocore is pre-1.0. See the [ADR](../../ai/adr/2026-12-22-v0.4.0-breaking-defaults.md).

## Out of scope

- Kafka `Subscribe` skips a failed message and later commits past it. Deferred by the owner; needs a retry and dead-letter decision.
- Migrating consuming services, tagging and publishing.
