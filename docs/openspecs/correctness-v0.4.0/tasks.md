# Tasks: gocore v0.4.0

- [x] 1. `stderr`: `Wrap` signature, copy-on-write `With*`
- [x] 2. `stdres`, `stdgin`: log 5xx causes, `ErrorWriter`
- [x] 3. `httpmw`: error format and query logging options
- [x] 4. `httpserver`: `Host`, `ReadHeaderTimeout`, `TrustedProxies`, `WithListener`, `WithErrorWriter`, CORS off by default, recovery fix
- [x] 5. `iam`: strict validator, no identity without an id
- [x] 6. `database`: `SQLState`, `IsUnavailable`, `WrapError` mapping
- [x] 7. `env`: variable names in errors, `min`/`max`, `WithAllowEmpty`
- [x] 8. `stdlog`: numeric token counters
- [x] 9. README files, CHANGELOG, ADR
- [x] 10. `make verify`

Review follow-up (acceptance cases in [specs.md](specs.md)):

- [x] 11. `stdlog`: exempt only named token counters
- [x] 12. `iam`: exact integer ids, same rule for JWT and OAuth2
- [x] 13. `env`: no values in error causes, decode and validation problems together, `float32` bounds
- [x] 14. `httpmw`, `httpserver`: 1xx responses, logger outside recovery, aborted requests, port check
- [x] 15. `database`: `gorm.ErrForeignKeyViolated`
- [x] 16. README examples, CHANGELOG, ADR
- [x] 17. `make verify` after the follow-up

Second review:

- [x] 18. `httpserver`: no Gin redirect before the middleware
- [x] 19. `env`: numbers that do not fit, problems inside nil `*struct` sections
- [x] 20. `httpmw`: keep a 101 the handler sent when logging an abort
- [x] 21. `database`: closed-connection text never overrides a statement error
- [x] 22. `iam`: `ClockSkew` documented and tested as `exp` and `nbf` only
- [x] 23. Tests for an invalid port with `WithListener` and for the interim 103
- [x] 24. `make verify` after the second review

Third review:

- [x] 25. `stdlog`, `iam`: no URL query or credentials in logged causes
- [x] 26. `httpmw`, `httpserver`: aborts on HTTP/2 and behind replaced writers
- [x] 27. `database`: connection errors by type along the chain, MySQL `ErrInvalidConn`
- [x] 28. `env`: exact JSON integers, `NaN` bounds
- [x] 29. Tests for the listed coverage gaps
- [x] 30. `make verify` after the third review

Fourth review:

- [x] 31. `stdlog`: URLs without a path, unescaped passwords, `slog.LogValuer` with custom handlers
- [x] 32. `env`: integers just below int64, integers written as floats
- [x] 33. `database`: a read timeout is not unavailability
- [x] 34. CHANGELOG and README: Go and dependency versions, `RedirectFixedPath`
- [x] 35. `make verify` after the fourth review

Fifth review:

- [x] 36. `stdlog`: groups under a sensitive key, numeric password prefixes in URLs
- [x] 37. `httpserver`: no forwarded client IP on Unix sockets without trusted proxies, `Host` syntax check
- [x] 38. `httpmw`, `httpserver`: abort state in the request context, no stale `Content-Type` on error bodies
- [x] 39. `env`: JSON fractions that round to a whole number
- [x] 40. README files, CHANGELOG, ADR
- [x] 41. `make verify` after the fifth review

Sixth review:

- [x] 42. `iam`: conflicting claim names
- [x] 43. `stdlog`: several URLs in one match, `SanitizeAttr` groups, `WithGroup`
- [x] 44. `env`: fields with only a `json` tag, rounded fractions in preset interfaces
- [x] 45. `httpmw`, `httpserver`: 500 for an invalid status; `Host` zones with brackets
- [x] 46. README files, CHANGELOG, ADR
- [x] 47. `make verify` after the sixth review

Seventh review:

- [x] 48. `env`: field name for values rejected by a preset interface, tags of unexported fields
- [x] 49. `iam`: nested `url.Error` causes, blank claim names
- [x] 50. `database`: canceled network errors, closed pgxpool
- [x] 51. `httpserver`: flushed and body-less error answers
- [x] 52. `stdlog`: `WithGroup("")`, credentials without a host before a comma
- [x] 53. `make verify` after the seventh review

Eighth review:

- [x] 54. `queue/kafka`: retry instead of skipping, config checks, async failures logged
- [x] 55. `database`: startup deadline, placeholders in SQL logs, cursor order, offset overflow
- [x] 56. `env`: recursive types; `cache`: caller deadlines
- [x] 57. `httpmw`, `stdres`, `stdgin`: flush through `Unwrap`, `Vary`, encoding failures
- [x] 58. `iam`: provider outages, errors on fallback roles
- [x] 59. `monitor`: panics, custom registry, Sentry sample rate
- [x] 60. `lock`: documented limits; `make mocks-check` exit code
- [x] 61. `make verify` after the eighth review
