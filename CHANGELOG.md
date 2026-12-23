# Changelog

All notable changes to gocore. Format follows [Keep a Changelog](https://keepachangelog.com/);
gocore is pre-1.0, so a minor version may contain breaking changes. Each one lists a migration step.

## [Unreleased] - planned as 0.4.0

Correctness fixes and safe defaults. Background: `docs/openspecs/correctness-v0.4.0/`.

### Changed (breaking)
- **`iam.NewJWTValidator` returns `(*JWTValidator, error)`** and rejects an empty secret or a non-HMAC method.
  An empty `SigningMethod` now means HS256 only. Tokens without `exp` or without a user id are rejected (401);
  `OAuth2Validator` also rejects a userinfo response without an id.
  **Migration:** handle the error; reissue tokens that never expire.
- **`iam.NewJWTValidator` and `NewJWTSigner` reject conflicting claim names**: `IDClaim` or `RolesClaim` set to `iss`, `aud`, `exp`, `nbf`,
  `iat` or `typ`, a name with white space around it, or one claim holding both the id and the roles. With `IDClaim: "typ"` every user got the same id.
  **Migration:** use another claim name; with `IDClaim: "role"` or `"roles"` also set `RolesClaim`.
- **`iam` user ids are a non-blank string or an integer.** Integers are kept exactly (they were rounded above 2^53, so two users
  could share an identity), a numeric `id` is accepted as well as a numeric `sub`, and a numeric `sub` now wins over `id`.
  Fractions and exponents are rejected. **Migration:** if you stored rounded ids above 2^53, map them to the exact ones.
- **`httpserver.New` returns `(Server, error)`** and has safe defaults:
  - CORS is off until `AllowOrigins` is set (it was `*`). **Migration:** list the origins of your web clients.
  - `X-Forwarded-For` is ignored unless the sender is in `TrustedProxies` (every sender was trusted).
    **Migration:** list your reverse proxy, otherwise its address is logged as the client IP.
    Set it in `Config`: `Engine().SetTrustedProxies` alone has no effect. On a Unix socket a non-empty list trusts every connection.
  - `ReadHeaderTimeout` defaults to 5s.
  - Gin's redirects to a similar route (`/path/` or `/PATH` to `/path`) are off, because they skip every middleware and in debug
    mode print the query. Such a request is now a 404. **Migration:** call the exact path, or set
    `srv.Engine().RedirectTrailingSlash = true` (slash) or `RedirectFixedPath = true` (case, extra slashes).
  - A port outside 1-65535 is an error from `New` (0 still means 8080; a negative port used to mean it too), and so is a
    `Host` that is neither an IP address nor a host name.
- **Request logs leave out the query string** (`httpserver` and `httpmw`). **Migration:** set `Config.LogQuery` or use `WithQuery()`.
- **`stderr.Wrap(code, err, message) error`**: the message is required and the result is an `error`, so `Wrap(code, nil, ...)` is
  really `nil`. An empty message becomes the code's name; the text of `err` is never shown to clients.
  **Migration:** pass a message; replace `Wrap(...).WithKey(k)` with `New(code, message).WithKey(k).WithCause(err)`.
- **`WithDetails`, `WithKey` and `WithCause` return a copy** and leave the receiver unchanged. **Migration:** use the returned value.
- **`stdres.LogUnclassified` is replaced by `stdres.LogServerError`**, which also logs classified 5xx errors with their cause.
- `database.WrapError` maps SQLSTATE 23505 and 23503, and `gorm.ErrForeignKeyViolated`, to `CodeConflict` (409) and lost connections to `CodeUnavailable` (503);
  they were `CodeDatabaseError` (500).
- `env.Load` messages name the environment variable (`APP_PORT must be a valid int`) and list every problem in the error text,
  including required fields and bounds when another value cannot be decoded. Decoder and parser errors are no longer attached as
  the cause, because they can quote values.
- Requires Go 1.27.5 (was 1.27.3). Dependencies are updated to their latest releases, among them `golang-jwt/jwt` 5.4.0, `go-redis` 9.24.1,
  `redsync` 4.18.2, `validator` 10.30.6, `sentry-go` 0.50.1 and `firebase.google.com/go` 4.23.0.
- **`env.Load` rejects a number that does not fit its field** (257 in a `uint8`, -1 in a `uint`, 80.5 in an `int`). It was converted
  silently, so a wrapped value could pass `min` and `max`. **Migration:** correct the value or widen the field;
  in YAML and TOML write integers from 2^53 up as plain digits, not as `1e18` or `9007199254740993.0`.
- **Kafka `consumer.Subscribe` retries a failed message** until the handler returns nil or the context ends, waiting 200ms to 30s in
  between. It used to go on, and the next commit skipped the failed message for good. **Migration:** make handlers idempotent; for a
  message that can never succeed, send it to a dead-letter topic and return nil, otherwise it blocks the consumer.
- **`iam.Authorize` tries every role of the identity** when the resolved subject is denied. An identity with exactly one role was
  not tried when a custom resolver returned another subject, so such a request may now be allowed. An enforcer error on a fallback
  role is a 500 (it was a 403). **Migration:** if you use a custom resolver, check that no role has a policy it should not have.
- `iam.OAuth2Validator` returns `CodeUnavailable` (503) when the provider answers 5xx or 429; it was 401.
- The default SQL log shows placeholders instead of parameter values, also with a `WithGormConfig` that has no `Logger`.
  **Migration:** to see values while debugging, pass your own logger with `WithLogger`.
- `Vary: Origin` is on every response while CORS is on, also for `*` and for requests without `Origin`.
- `sentry.Config.TracesSampleRate` now takes effect, so services that start transactions send them. **Migration:** set it to 0 to
  keep tracing off, or lower it from the 1.0 of `DefaultConfig`.

### Added
- `prom.HandlerFor` serves a custom Prometheus registry; `prom.Handler` and `promgin.Handler` only serve the default one.
- `httpserver.Config.Host`, `ReadHeaderTimeout`, `TrustedProxies`, `LogQuery`, and `httpserver.WithListener`.
- Custom error format: `httpserver.WithErrorWriter`, `httpmw.ErrorWriter`, `stdres.WithErrorWriter`. It covers recovery, `stdgin.Error`,
  `stdres.WriteError`, `iamgin` and `iamhttp`. `stdres.RenderError` and `stdgin.RenderError` respond without logging.
- `database.SQLState` and `database.IsUnavailable` (lost or refused connections, closed pools, MySQL's `invalid connection`; not
  read timeouts, canceled requests or failed statements).
- `env`: `min` and `max` tags for numbers and durations, and `WithAllowEmpty`.
- `httpmw.LogPanic`, `httpmw.CloseConnection` and `httpmw.DiscardBodyHeaders`, shared by both recovery middleware, and
  `httpmw.LogAbortedRequest`.

### Fixed
- `database`: the startup context also ends a connection attempt in progress, including MySQL's version query. `Connect` no longer
  changes the `gorm.Config` it is given.
- `consumer.New` returns an error for `MinBytes` above `MaxBytes` and for an unknown `StartOffset`, which made it panic. The default
  `MinBytes` follows a lower `MaxBytes`.
- Kafka: a failed background write of an async producer is logged.
- `pagination.Cursor` replaces an `ORDER BY` already on the query, which made pages skip and repeat rows. `pagination.Offset` returns
  no rows for a page number so large that the offset overflowed; it returned the first page.
- `env.Load` accepts a struct type that contains itself; it crashed with a stack overflow.
- `cache`: commands end at the caller's deadline instead of waiting for `ReadTimeout`.
- `httpmw.RequestLogger`: flushing works through writers that only have `Unwrap`, and `http.ResponseController` reports
  `http.ErrNotSupported` when nothing can be flushed.
- `stdres` and `stdgin` answer 500 when the data cannot be encoded; they sent the success status with an empty body.
- `promgin.Middleware` records requests that panic.
- `lock` documents that it cannot rule out two holders; the README promised protection against split-brain.
- `make mocks-check` fails when mockery fails.
- `httpserver.RecoveryMiddleware` no longer appends an error body to a response that has started, and closes the connection on
  `http.ErrAbortHandler` like `httpmw.Recovery`.
- `stdlog` no longer redacts numbers under well-known token counter names such as `max_tokens=4096`.
- A panicking request gets its request log line: `httpserver` now runs the request logger outside recovery, and the `httpmw` docs
  show that order. **Migration:** put `httpmw.RequestLogger` before `httpmw.Recovery` in your own chain.
- `httpmw` no longer takes 103 Early Hints for the final response: a later panic is answered with a 500, and the final status is logged.
- `stdlog` removes the credentials and query of URLs inside errors, so a logged cause no longer exposes them. `iam.OAuth2Validator`
  also leaves its userinfo URL out of the error.
- `http.ErrAbortHandler` resets the stream on HTTP/2, where the client used to see a complete response, and in `httpserver` it
  also works when a middleware replaced Gin's response writer. A 500 after a panic is no longer lost in such a writer or labelled
  with its `Content-Encoding`.
- `env` reads JSON integers above 2^53 exactly, also when written as `9007199254740993.0`, and `NaN` no longer passes `max`.
  An integer field rejects a JSON fraction that `float64` rounds to a whole number, such as `8.0000000000000001`.
- `stdlog` redacts every member of a group under a sensitive key (`access_token={value: ...}`), except token counters. This includes
  groups opened with `WithGroup` and `SanitizeAttr` used directly as a `ReplaceAttr`.
- `env` reads fields that only have a `json` tag: `json:"max_workers"` was bound to `SVC_MAX_WORKERS`, but the value was ignored.
- A handler that sets an invalid status such as 99 gets a 500 from recovery, in `httpmw` and `httpserver`; the client saw an empty 200.
- `httpmw.RequestLogger` logs an aborted request as aborted also when a middleware between it and `Recovery` replaced the writer.
- A 500 after a panic no longer keeps the `Content-Type` or `Content-Disposition` of the response the handler had started to prepare.
- `env` bounds on `float32` fields are compared at the field's precision, so `0.1` satisfies `max:"0.1"`.

## [0.3.1] - 2026-10-28 and [0.3.2] - 2026-10-28

### Added
- `httpmw`: framework-neutral `net/http` middleware (`RequestID`, `Recovery`, `RequestLogger`, `CORS`) for Chi,
  `http.ServeMux` and any router built on `net/http`. The Gin middleware in `httpserver` now shares its CORS
  decision, request-ID validation and request-log format with it (behaviour unchanged).
- `iam/iamhttp`: `JWT` (bearer header or cookie) and `Casbin` middleware for `net/http`, the counterpart of `iamgin`.
- `httpmw.RequestLogger(httpmw.WithClientIP(fn))`: log a client IP resolved by your own trusted-proxy logic.

### Fixed
- `httpmw.Recovery` no longer turns `panic(http.ErrAbortHandler)` into a clean end of response: it closes the
  connection (HTTP/1.x) so a truncated body, for example from `httputil.ReverseProxy`, reaches the client as an error.
- The `httpmw` docs no longer suggest Chi's `middleware.RealIP`, which Chi deprecated because it lets any client
  choose the address that is logged and rate limited; they point to trusted-proxy resolution instead.

## [0.3.0] - 2026-10-28

### Changed (breaking)
- **`database` no longer imports any driver.** The core package connects through a `gorm.Dialector`
  and drivers live in sub-packages, so a service carries only the driver it uses (a Postgres-only
  service no longer vendors `go-sqlite3` or the MySQL driver).
  - Removed: `database.New`, `database.NewPostgres`, `database.NewMySQL`, `database.NewSQLite`.
  - Added: `database.Open` / `database.Connect` (take a dialector), `database/postgres`,
    `database/mysql`, `database/sqlite` (each with `New` and `Open`), and `database/anydriver`
    (`New` selects the driver from `Config.Driver`; it links every driver).
  - **Migration:**

    | Before | After |
    |---|---|
    | `database.New(ctx, cfg)` (driver known at compile time) | `postgres.New(ctx, cfg)` (or `mysql.New`, `sqlite.New`) |
    | `database.New(ctx, cfg)` (driver from config) | `anydriver.New(ctx, cfg)` |
    | `database.NewPostgres(ctx, cfg)` | `postgres.Open(ctx, cfg)` |
    | `database.NewMySQL(ctx, cfg)` | `mysql.Open(ctx, cfg)` |
    | `database.NewSQLite(ctx, cfg)` | `sqlite.Open(ctx, cfg)` |

    Import paths: `github.com/baby-hero-404/gocore/database/{postgres,mysql,sqlite,anydriver}`.

### Added
- `iam.JWTConfig.IDClaim` and `RolesClaim`: read the user id and roles from custom claim names
  (for example `userId`). Empty keeps the previous lookup (`sub`/`id`, `roles`/`role`).
- `iam.JWTConfig.TokenType`: `JWTSigner` writes it as the `typ` claim and `JWTValidator` rejects
  tokens whose `typ` differs. **Services that issue more than one kind of token (access and
  refresh) must set it on every signer and validator**, otherwise the tokens are interchangeable.
  Tokens issued without `typ` are rejected by a validator that has `TokenType` set, so enabling it
  signs users out once.
- `JWTSigner` also writes the configured `IDClaim` next to `sub`.

## [0.2.0] - 2026-10-28

### Changed (breaking)
- `httpserver.Server.Start` now takes a context: `Start(ctx)` blocks until the server fails or
  `ctx` is cancelled, then shuts down gracefully within `Config.ShutdownTimeout` (default 10s) and
  returns nil. **Migration:** call `srv.Start(ctx)`, usually with `signal.NotifyContext`.
- Mocks are generated by mockery (`make mocks`). Constructors take the test: `NewDatabase(t)`;
  expectations are available through `.EXPECT()`. Unmocked calls panic instead of returning zero
  values. **Migration:** pass `t`, set expectations, regenerate your own mocks if you embed ours.
- `stdres.FromError` no longer puts the text of unclassified errors (anything that is not a
  `*stderr.Error`) in the response: clients get `"internal server error"`. The real error is logged
  once with the request ID by `stdgin.Error` / `stdres.WriteError` (`stdres.LogUnclassified`).
  **Migration:** wrap errors you want shown with `stderr`; tests asserting raw messages must change.
- CORS: `"*"` in `AllowOrigins` answers with the literal `*` and never with credentials; only
  origins listed explicitly receive `Access-Control-Allow-Credentials`. Origins that match nothing,
  and requests without an `Origin` header, receive no CORS headers. **Migration:** list origins
  explicitly when `AllowCredentials` is set.
- `lock.Acquire` separates failures: contention is `CodeLockHeld` (409), an unreachable Redis is
  `CodeUnavailable` (503) and a cancelled context is `CodeTimeout` (504). It used to report every
  failure as `CodeLockHeld`.
- `iam.JWTValidator` enforces `SigningMethod`, `Issuer`, `Audience` and `ClockSkew` when they are
  set (they were ignored before). Tokens that do not match are rejected.
- Secret fields are excluded from JSON: `database.Config.DSN`, `cache.Config.Password`,
  `iam.JWTConfig.Secret`, `sentry.Config.DSN` (`json:"-"`). Configuration loaded through
  `env.Load` (mapstructure) is unaffected.
- `database.WrapError` maps deadline and network timeouts to `CodeTimeout` (504).
- `X-Request-ID` from clients is reused only if it is at most 128 characters from
  `A-Z a-z 0-9 - _ . : / + = @`; otherwise a UUID replaces it.

### Added
- `database/pagination`: cursor (HMAC-signed, multi-column keyset) and offset pagination.
- `monitor/prom`: real in-flight request gauge (`gocore_http_in_flight_requests`).
- `stdlog.ContextWithRequestID`, `stderr.FromPanic`, `stdres.LogUnclassified`.
- Quality gates: golangci-lint, gitleaks, govulncheck (`make vuln`), architecture tests, coverage
  ratchet (`make verify`).
