package env

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
)

type bounded struct {
	Port    int           `mapstructure:"port" min:"1" max:"65535"`
	Ratio   float64       `mapstructure:"ratio" max:"1"`
	Workers uint          `mapstructure:"workers" min:"1"`
	Timeout time.Duration `mapstructure:"timeout" min:"1s"`
	Limit   *int          `mapstructure:"limit" min:"10"`
	DB      struct {
		Host string `mapstructure:"host" required:"true"`
		Pool int    `mapstructure:"pool-size" min:"1"`
	} `mapstructure:"db"`
}

func defaults() bounded {
	c := bounded{Port: 8080, Workers: 2, Timeout: 5 * time.Second}
	c.DB.Host, c.DB.Pool = "localhost", 5
	return c
}

func TestLoad_ErrorsNameTheVariable(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		code stderr.Code
		want []string
	}{
		{"not a number", map[string]string{"SVC_PORT": "s3cret"}, stderr.CodeInvalidParam, []string{"SVC_PORT must be a valid int"}},
		{"several undecodable", map[string]string{"SVC_PORT": "x", "SVC_TIMEOUT": "soon"}, stderr.CodeInvalidParam, []string{"SVC_PORT", "SVC_TIMEOUT must be a valid time.Duration"}},
		{"nested key", map[string]string{"SVC_DB_POOL_SIZE": "x"}, stderr.CodeInvalidParam, []string{"SVC_DB_POOL_SIZE"}},
		{"below min", map[string]string{"SVC_PORT": "0", "SVC_DB_POOL_SIZE": "-1"}, stderr.CodeValidationFailed, []string{"SVC_PORT must be at least 1", "SVC_DB_POOL_SIZE must be at least 1"}},
		{"above max", map[string]string{"SVC_PORT": "70000", "SVC_RATIO": "1.5"}, stderr.CodeValidationFailed, []string{"SVC_PORT must be at most 65535", "SVC_RATIO must be at most 1"}},
		{"unsigned and duration", map[string]string{"SVC_WORKERS": "0", "SVC_TIMEOUT": "10ms"}, stderr.CodeValidationFailed, []string{"SVC_WORKERS", "SVC_TIMEOUT must be at least 1s"}},
		{"pointer", map[string]string{"SVC_LIMIT": "3"}, stderr.CodeValidationFailed, []string{"SVC_LIMIT must be at least 10"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			cfg := defaults()
			err := Load("svc", &cfg)
			if got := errCode(t, err); got != tt.code {
				t.Fatalf("code = %v, want %v (%v)", got, tt.code, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error %q exposes the value", err)
			}
		})
	}
}

func TestLoad_RequiredNamesTheVariable(t *testing.T) {
	cfg := defaults()
	cfg.DB.Host = ""
	if err := Load("svc", &cfg); err == nil || !strings.Contains(err.Error(), "SVC_DB_HOST is required") {
		t.Errorf("got %v", err)
	}
}

func TestLoad_ValidBoundsKeepDefaults(t *testing.T) {
	t.Setenv("SVC_PORT", "65535")
	cfg := defaults()
	if err := Load("svc", &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 65535 || cfg.Workers != 2 || cfg.Timeout != 5*time.Second || cfg.Limit != nil {
		t.Errorf("got %+v", cfg)
	}
}

func TestLoad_UnusableBoundTag(t *testing.T) {
	var badNumber struct {
		N int `min:"abc"`
	}
	var badKind struct {
		S string `max:"3"`
	}
	for name, target := range map[string]any{"bad number": &badNumber, "bad kind": &badKind} {
		t.Run(name, func(t *testing.T) {
			err := Load("svc", target)
			var se *stderr.Error
			if !errors.As(err, &se) || !strings.Contains(err.Error(), "unusable") {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestLoad_AllowEmpty(t *testing.T) {
	t.Setenv("SVC_DB_HOST", "")
	file := writeFile(t, t.TempDir(), "x.env", "SVC_DB_HOST=from-file\n")

	kept := defaults()
	if err := Load("svc", &kept); err != nil || kept.DB.Host != "localhost" {
		t.Errorf("an empty variable must count as unset by default: %q %v", kept.DB.Host, err)
	}
	cfg := defaults()
	err := Load("svc", &cfg, WithAllowEmpty(), WithEnvFile(file))
	if err == nil || !strings.Contains(err.Error(), "SVC_DB_HOST is required") {
		t.Errorf("the empty value must win over the default and the file: %+v %v", cfg, err)
	}
}
