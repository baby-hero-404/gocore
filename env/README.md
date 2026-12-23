# Package `env`

`env` provides structured configuration loading powered by Viper, with support for environment variables, `.env` files, YAML/JSON configuration files, and fail-fast startup validation for required fields.

## Features

- **Environment-first**: Automatically maps nested structs to environment variables (e.g. `APP_DATABASE_HOST` maps to `cfg.Database.Host`).
- **Fail-Fast Validation**: Validates fields marked with `required:"true"` or `validate:"required"`, and bounds with `min`/`max` (numbers and `time.Duration`), returning a typed `stderr.Error` (code `1001`) whose text names every offending variable, e.g. `APP_SERVER_PORT must be at most 65535`. A value that cannot be decoded is reported together with them (code `1000`), and so is a number that does not fit its field, such as `257` in a `uint8`, `-1` in a `uint` or `80.5` in an `int`. Integers in JSON files are read exactly, also above 2^53, and an integer field rejects a JSON fraction that `float64` would round to a whole number (`8.0000000000000001`); the YAML and TOML parsers round it first, so there it is read as `8`. In YAML and TOML write such integers as plain digits: a float form (`1e18`) may already be rounded, so an integer field rejects it. `NaN` violates every bound. A field is named by its `mapstructure` tag, else its `json` tag, else its field name, in files and environment variables alike (`json:"max_workers"` reads `APP_MAX_WORKERS`). Values are never included; for the same reason a config file that cannot be parsed is reported by path only, without the parser's message.
- **Viper Quirks Solved**: Recursively inspects and binds struct fields so environment variables populate cleanly even without a config file on disk.
- **Flexible Sources**: Combine `.env` files, config files (`config.yaml`), and environment variable overrides seamlessly.

## Usage

```go
package main

import (
    "log"
    "github.com/baby-hero-404/gocore/env"
)

type Config struct {
    Server struct {
        Port int `mapstructure:"port" min:"1" max:"65535"`
    } `mapstructure:"server"`
    Database struct {
        DSN string `mapstructure:"dsn" required:"true"`
    } `mapstructure:"database"`
}

func main() {
    var cfg Config
    cfg.Server.Port = 8080 // values already set are the defaults
    err := env.Load("MYAPP", &cfg, env.WithConfigFile("configs/config.yaml"), env.WithEnvFile(".env"))
    if err != nil {
        log.Fatalf("Config load error: %v", err)
    }
}
```

An environment variable set to an empty string counts as unset. With `env.WithAllowEmpty()` it overrides defaults and files instead, so `required` and `min` can reject it.

A struct type may contain itself through a pointer (`Next *Config`). The nested values come from the config file; an environment variable only overrides those that the file sets.
