# Specs: gocore v0.4.0 boundary cases

Each row is covered by a test in the named package.

## `iam`: user id

Applies to `sub` then `id`, or to `IDClaim` alone, in JWTs; and to `sub` then `id` in OAuth2 userinfo.

| Claim value | Result |
|---|---|
| `"u1"`, `"007"` | the string, unchanged |
| `42`, `9007199254740993`, 30-digit integer | the same digits |
| `1.5`, `1e3`, `true`, `{}`, `null`, `""`, `"  "` | not an id: try the next claim, then 401 |
| `sub: 42` and `id: "x"` | `42` |
| `sub: 1.5` and `id: "u1"` | `u1`; a configured `IDClaim` never falls back |

Claim names, checked by `NewJWTValidator` and `NewJWTSigner`:

| Configuration | Result |
|---|---|
| `IDClaim` or `RolesClaim` is `iss`, `aud`, `exp`, `nbf`, `iat` or `typ` | error |
| the same claim for both, counting the default lookups (`IDClaim: "role"` alone, `RolesClaim: "id"` alone) | error |
| `RolesClaim: "sub"` | error, the signer always writes the user id there |
| a claim name that is blank or has white space around it | error |

Numbers in `Identity.Metadata` are `float64`.

`ClockSkew` applies to `exp` and `nbf`. A token with a future `iat` is accepted.

## `stdlog`: redaction

| Attribute | Result |
|---|---|
| number under a listed counter name (`max_tokens`, `tokenCount`, `total-tokens`) | logged |
| string under the same name | redacted |
| number under any other key containing `token` (`accessToken`, `token`, `reset_token_code`) | redacted |
| URL inside an `error` value or a string under `error` or `err` | host and path kept; credentials, query and fragment redacted, also without a path (`https://h?a=b@c`) |
| URL whose password contains an unescaped `/`, `?` or `#` | everything after the scheme redacted |
| URL with a port and a later `@` (`app:1234/x@db`, also `https://h:8443/@name`) | everything after the scheme redacted |
| several URLs without white space between them (`https://a/x,https://u:p@b/y`) | each redacted; all of it when the first has a port and an `@` follows |
| `https://user:password,https://b/y`, credentials without a host | the credentials redacted |
| `slog.LogValuer` | resolved first, then the same rules, also with `WithHandler` |
| group under a sensitive key, also from a `slog.LogValuer`, `WithGroup` or with `SanitizeAttr` as `ReplaceAttr` | every member redacted at any depth, except listed token counters |
| URL under another key | unchanged |

## `env`: errors

| Input | Result |
|---|---|
| undecodable value, including a multiword duration | names the variable and type; no part of the value anywhere in the error chain |
| unparsable config file | names the file; no parser message |
| missing explicit config file | error that matches `fs.ErrNotExist` |
| undecodable value plus a missing required field and a bound violation | code 1000 with all three; the undecodable field appears once |
| the same mix inside a `*struct` that was nil | the same report; the pointer stays nil |
| `257` in a `uint8`, `-1` in a `uint`, `80.5` or `1e30` in an `int`, also in lists and maps | type error on the field, code 1000 |
| whole number written as a float | accepted |
| JSON fraction that rounds to a whole number (`8.0000000000000001`), also in lists and maps | integer field: type error; elsewhere the `float64`. YAML and TOML: read as the rounded number |
| the same fraction in an `any` that already holds an integer | type error on the field |
| field with only a `json` tag | read by that name from files and variables; a file key equal to the field name still works |
| JSON or YAML integer above 2^53 | the same integer |
| integer outside the field's range by one (`-9223372036854775809` in an `int64`) | type error |
| `9007199254740993.0` or `9007199254740993e0` in an integer field | JSON: the exact integer, checked against the bounds; YAML: type error |
| `NaN` in a field with `min` or `max` | bound violation |
| section given as a single value | names the section |
| `float32` value equal to its `min` or `max` | accepted |

## `httpmw` and `httpserver`: responses and logs

| Situation | Response | Request log |
|---|---|---|
| panic before the response | 500 through the `ErrorWriter` | ERROR, status 500 |
| `httpmw`: 103 then panic | 103, then 500 through the `ErrorWriter` | ERROR, status 500 |
| `httpmw`: 103 then 404 | 103, then 404 | WARN, status 404 |
| `http.ErrAbortHandler` on HTTP/2 | stream reset, the client sees an error | WARN `http request aborted` |
| `httpserver`: abort while a middleware inside recovery replaced the writer | connection closed or stream reset | WARN `http request aborted` |
| abort that cannot reach the connection, after a partial body | left as is | WARN that it cannot be closed, then WARN `http request aborted` |
| `httpmw`: abort behind a writer without `Unwrap`, between logger and recovery | closed if the writer can be hijacked | WARN `http request aborted` |
| panic after a middleware set `Content-Encoding` | plain 500 without that header | ERROR, status 500 |
| panic after the handler set `Content-Type` or `Content-Disposition` | 500 with the content type of the error body | ERROR, status 500 |
| invalid status (99, 1000) | 500 through the `ErrorWriter`; Gin ignores a status of 0 or less | ERROR, status 500 |
| `http.ErrAbortHandler`, nothing sent | connection closed | WARN `http request aborted`, status 0 |
| `httpmw`: 101 sent by the handler, then `http.ErrAbortHandler` | connection closed | WARN `http request aborted`, status 101 |
| `httpserver`: `/path/` or `/PATH` when only `/path` exists | 404 with a request ID | WARN, status 404; no query in any output, also in Gin's debug mode |
| `http.ErrAbortHandler` after a partial body | connection closed | WARN `http request aborted`, status already sent |

## `httpserver.New`: configuration

| Input | Result |
|---|---|
| port 0 | 8080 |
| port 1 to 65535 | accepted |
| port below 0 or above 65535 | validation error from `New`, also with `WithListener` |
| host is empty, an IP address without brackets, or a host name | accepted, not looked up |
| any other host (`[::1]`, `fe80::1%eth0]`, `h:80`, `bad host`, `300.1.1.1`) | validation error from `New`, also with `WithListener` |
| Unix listener, no trusted proxies | forwarding headers ignored; the raw remote address is logged |
| Unix listener, trusted proxies set | every connection trusted; the forwarded client IP is logged |
| bad port and bad trusted proxy | one validation error listing both |
| port already in use | error from `Start` |

## `database.WrapError`

| Error | Code |
|---|---|
| SQLSTATE 23503 (PostgreSQL) | `CodeConflict` (409) |
| `gorm.ErrForeignKeyViolated` (`TranslateError`; MySQL, SQLite) | `CodeConflict` (409) |
| `net.OpError` read timeout | `CodeTimeout` (504); `IsUnavailable` is false |
| `net.OpError` or DNS error of a canceled context | `CodeDatabaseError` (500); `IsUnavailable` false |
| closed `database/sql` or pgxpool pool, closed pgx connection, MySQL `ErrInvalidConn`, also wrapped | `CodeUnavailable` (503) |
| server error whose text is or contains `conn closed`, with or without a SQLSTATE, including `*mysql.MySQLError` | `CodeDatabaseError` (500) |

## Known limitations (non-blocking)

- A middleware registered **before** `RecoveryMiddleware` that replaces Gin's writer with one that has no `Unwrap` method prevents
  recovery from closing the connection. After a partial response the client sees a complete one; the log has a warning and
  `http request aborted`. `httpserver.New` registers recovery first, so only hand-built chains are affected. The README documents it,
  and a test pins the behaviour. No further handling is planned.
