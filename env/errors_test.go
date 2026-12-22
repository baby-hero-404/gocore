package env

import (
	"errors"
	"io/fs"
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
)

// chainText joins the text of err and of everything it wraps.
func chainText(err error) string {
	var b strings.Builder
	for ; err != nil; err = errors.Unwrap(err) {
		b.WriteString(err.Error() + "\n")
	}
	return b.String()
}

func TestLoad_NeverExposesValues(t *testing.T) {
	type config struct {
		Timeout time.Duration `mapstructure:"timeout"`
		Port    int           `mapstructure:"port"`
		Debug   bool          `mapstructure:"debug"`
	}
	tests := []struct {
		name string
		env  map[string]string
		file string // name of a config file holding body
		body string
		want string
	}{
		{name: "multiword duration", env: map[string]string{"SVC_TIMEOUT": "hunter2 correct horse"}, want: "SVC_TIMEOUT must be a valid time.Duration"},
		{name: "duration with unknown unit", env: map[string]string{"SVC_TIMEOUT": "5hunter2 horse"}, want: "SVC_TIMEOUT"},
		{name: "int", env: map[string]string{"SVC_PORT": "hunter2 correct"}, want: "SVC_PORT"},
		{name: "bool", env: map[string]string{"SVC_DEBUG": "hunter2 correct"}, want: "SVC_DEBUG"},
		{name: "yaml that is not a mapping", file: "c.yaml", body: "hunter2 plain\n", want: "c.yaml"},
		{name: "malformed json", file: "c.json", body: `{"port": hunter2}`, want: "c.json"},
		{name: "malformed toml", file: "c.toml", body: "port = hunter2 x\n", want: "c.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			optionSets := [][]Option{nil}
			if tt.file != "" {
				dir := t.TempDir()
				path := writeFile(t, dir, tt.file, tt.body)
				ext := strings.TrimPrefix(filepath.Ext(tt.file), ".")
				optionSets = [][]Option{{WithConfigFile(path)}, {WithConfigName("c"), WithConfigType(ext), WithConfigPath(dir)}}
			}
			for _, opts := range optionSets {
				var cfg config
				err := Load("svc", &cfg, opts...)
				if got := errCode(t, err); got != stderr.CodeInvalidParam {
					t.Fatalf("code = %v (%v)", got, err)
				}
				text := chainText(err)
				if strings.Contains(text, "hunter2") || !strings.Contains(text, tt.want) {
					t.Errorf("error %q must contain %q and no value", text, tt.want)
				}
			}
		})
	}
}

func TestLoad_MissingConfigFileKeepsCause(t *testing.T) {
	var cfg bounded
	err := Load("svc", &cfg, WithConfigFile(filepath.Join(t.TempDir(), "none.yaml")))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want fs.ErrNotExist in the chain", err)
	}
}

func TestLoad_ReportsDecodeAndValidationProblemsTogether(t *testing.T) {
	t.Setenv("SVC_PORT", "abc")
	t.Setenv("SVC_WORKERS", "0")
	cfg := defaults()
	cfg.DB.Host = ""
	cfg.Port = 0 // the failed field must be reported once, as undecodable, not also as out of bounds

	err := Load("svc", &cfg)
	var se *stderr.Error
	if !errors.As(err, &se) || se.Code != stderr.CodeInvalidParam {
		t.Fatalf("got %v", err)
	}
	got := map[string]string{}
	for _, d := range se.Details {
		got[d.Field] = d.Tag
	}
	want := map[string]string{"port": "type", "workers": "min", "db.host": "required"}
	if len(se.Details) != len(want) {
		t.Errorf("details = %+v, want %v", se.Details, want)
	}
	for field, tag := range want {
		if got[field] != tag {
			t.Errorf("%s: tag = %q, want %q", field, got[field], tag)
		}
	}
}

func TestLoad_SectionGivenAsValue(t *testing.T) {
	file := writeFile(t, t.TempDir(), "c.yaml", "db: hunter2\n")
	cfg := defaults()
	err := Load("svc", &cfg, WithConfigFile(file))
	if err == nil || !strings.Contains(err.Error(), "db must be a section") || strings.Contains(chainText(err), "hunter2") {
		t.Errorf("got %v", err)
	}
}

func TestLoad_Float32Bounds(t *testing.T) {
	type config struct {
		Ratio float32 `mapstructure:"ratio" min:"0.1" max:"0.3"`
	}
	for value, ok := range map[string]bool{"0.1": true, "0.3": true, "0.2": true, "0.09999": false, "0.30001": false} {
		t.Setenv("SVC_RATIO", value)
		var cfg config
		if err := Load("svc", &cfg); (err == nil) != ok {
			t.Errorf("ratio %s: err = %v, want ok = %v", value, err, ok)
		}
	}
}

type poolSection struct {
	Host  string `mapstructure:"host" required:"true"`
	Size  int    `mapstructure:"size" max:"8"`
	Wait  int    `mapstructure:"wait"`
	Inner *struct {
		Name string `mapstructure:"name" required:"true"`
		Port int    `mapstructure:"port"`
	} `mapstructure:"inner"`
}

func TestLoad_ReportsSiblingsInPointerSections(t *testing.T) {
	type config struct {
		Pool  *poolSection `mapstructure:"pool"`
		Other *poolSection `mapstructure:"other"` // no source sets it, so it stays optional
	}
	want := map[string]string{"pool.wait": "type", "pool.host": "required", "pool.size": "max", "pool.inner.port": "type", "pool.inner.name": "required"}
	check := func(t *testing.T, err error) {
		t.Helper()
		var se *stderr.Error
		if !errors.As(err, &se) || se.Code != stderr.CodeInvalidParam {
			t.Fatalf("got %v", err)
		}
		got := map[string]string{}
		for _, d := range se.Details {
			got[d.Field] = d.Tag
		}
		if len(se.Details) != len(want) || !maps.Equal(got, want) {
			t.Errorf("details = %+v, want %v", se.Details, want)
		}
	}

	t.Run("environment", func(t *testing.T) {
		for k, v := range map[string]string{"SVC_POOL_WAIT": "abc", "SVC_POOL_SIZE": "9", "SVC_POOL_INNER_PORT": "abc"} {
			t.Setenv(k, v)
		}
		var cfg config
		check(t, Load("svc", &cfg))
		if cfg.Pool != nil {
			t.Error("a section that failed to decode must stay nil")
		}
	})
	t.Run("file", func(t *testing.T) {
		file := writeFile(t, t.TempDir(), "c.yaml", "pool:\n  wait: abc\n  size: 9\n  inner:\n    port: abc\n")
		var cfg config
		check(t, Load("svc", &cfg, WithConfigFile(file)))
	})
	t.Run("nil section inside a preset one", func(t *testing.T) {
		file := writeFile(t, t.TempDir(), "c.yaml", "pool:\n  wait: abc\n  size: 9\n  inner:\n    port: abc\n")
		cfg := config{Pool: &poolSection{}}
		check(t, Load("svc", &cfg, WithConfigFile(file)))
		if cfg.Pool.Inner != nil {
			t.Error("a section that failed to decode must stay nil")
		}
	})
}

func TestLoad_RejectsNumbersThatDoNotFit(t *testing.T) {
	type config struct {
		Workers uint8            `mapstructure:"workers" max:"8"`
		Level   int8             `mapstructure:"level"`
		Port    int              `mapstructure:"port"`
		Size    *uint            `mapstructure:"size"`
		Ratio   float32          `mapstructure:"ratio"`
		Wait    time.Duration    `mapstructure:"wait"`
		List    []uint8          `mapstructure:"list"`
		Limits  map[string]uint8 `mapstructure:"limits"`
	}
	tests := []struct {
		name, ext, body string
		field           string // "" = accepted
	}{
		{"uint8 wraps to an allowed value", "yaml", "workers: 257", "workers"},
		{"negative unsigned", "yaml", "workers: -1", "workers"},
		{"int8", "yaml", "level: 200", "level"},
		{"int8 below", "yaml", "level: -129", "level"},
		{"above int64", "yaml", "port: 9223372036854775808", "port"},
		{"fraction", "yaml", "port: 80.5", "port"},
		{"float beyond int64", "yaml", "port: 1e30", "port"},
		{"yaml integer below int64", "yaml", "port: -9223372036854775809", "port"},
		{"yaml float too large to be exact", "yaml", "port: 9007199254740993.0", "port"},
		{"infinity", "yaml", "port: .inf", "port"},
		{"not a number", "yaml", "port: .nan", "port"},
		{"negative through a pointer", "yaml", "size: -1", "size"},
		{"float32", "yaml", "ratio: 1e300", "ratio"},
		{"duration", "yaml", "wait: 1e30", "wait"},
		{"list element", "yaml", "list: [1, 257]", "list"},
		{"map value", "yaml", "limits: {a: 257}", "limits"},
		{"json number", "json", `{"workers": 257}`, "workers"},
		{"json fraction that rounds to the bound", "json", `{"workers": 8.0000000000000001}`, "workers"},
		{"json fraction that rounds up", "json", `{"port": 7.9999999999999999}`, "port"},
		{"json fraction that rounds to zero", "json", `{"port": 1e-400}`, "port"},
		{"json fraction with an extreme exponent", "json", `{"port": 1e-9999999}`, "port"},
		{"json fraction through a pointer", "json", `{"size": 3.0000000000000001}`, "size"},
		{"json fraction in a list", "json", `{"list": [1, 8.0000000000000001]}`, "list"},
		{"json fraction in a map", "json", `{"limits": {"a": 8.0000000000000001}}`, "limits"},
		{"json fraction in a duration", "json", `{"wait": 5.0000000000000001}`, "wait"},
		{"json fraction in a float", "json", `{"ratio": 1.00000000000000001}`, ""},
		{"json whole numbers with a fraction part or exponent", "json", `{"workers": 8.0, "port": 8.08e3}`, ""},
		{"boundaries", "yaml", "workers: 8\nlevel: -128\nport: 9223372036854775807\nsize: 0\nratio: 0.1\nwait: 5\nlist: [255]\nlimits: {a: 255}", ""},
		{"whole json numbers", "json", `{"workers": 8, "port": 8080, "size": 3, "ratio": 1}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := writeFile(t, t.TempDir(), "c."+tt.ext, tt.body)
			var cfg config
			err := Load("svc", &cfg, WithConfigFile(file))
			if tt.field == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var se *stderr.Error
			if !errors.As(err, &se) || len(se.Details) != 1 || se.Details[0].Field != tt.field || se.Details[0].Tag != "type" {
				t.Errorf("got %+v, want one type problem on %s", err, tt.field)
			}
		})
	}
}

func TestLoad_KeepsLargeIntegersExact(t *testing.T) {
	type config struct {
		ID    int64          `mapstructure:"id" max:"9223372036854775807"`
		Big   uint64         `mapstructure:"big"`
		IDs   []int64        `mapstructure:"ids"`
		Extra map[string]any `mapstructure:"extra"`
	}
	for ext, body := range map[string]string{
		"json": `{"id": 9007199254740993, "big": 18446744073709551615, "ids": [9223372036854775807, -9223372036854775808], "extra": {"n": 7}}`,
		"yaml": "id: 9007199254740993\nbig: 18446744073709551615\nids: [9223372036854775807, -9223372036854775808]\n",
	} {
		t.Run(ext, func(t *testing.T) {
			var cfg config
			if err := Load("svc", &cfg, WithConfigFile(writeFile(t, t.TempDir(), "c."+ext, body))); err != nil {
				t.Fatal(err)
			}
			if cfg.ID != 9007199254740993 || cfg.Big != math.MaxUint64 || !slices.Equal(cfg.IDs, []int64{math.MaxInt64, math.MinInt64}) {
				t.Errorf("got %+v", cfg)
			}
			if n, ok := cfg.Extra["n"].(float64); ext == "json" && (!ok || n != 7) {
				t.Errorf("an ordinary JSON number in a map must stay float64, got %#v", cfg.Extra["n"])
			}
		})
	}
	for name, body := range map[string]string{
		"below int64": `{"id": -9223372036854775809}`, "rounds to the lowest int64": `{"id": -9223372036854776832}`,
		"in a list":   `{"ids": [-9223372036854775809]}`,
		"above int64": `{"id": 9223372036854775808}`, "above uint64": `{"big": 18446744073709551616}`,
		"above float64": `{"extra": {"n": [1e400]}}`, "trailing data": `{"id": 1} {"id": 2}`,
	} {
		var cfg config
		if err := Load("svc", &cfg, WithConfigFile(writeFile(t, t.TempDir(), "c.json", body))); err == nil {
			t.Errorf("%s: accepted as %+v", name, cfg)
		}
	}
}

func TestLoad_NaNViolatesBounds(t *testing.T) {
	t.Setenv("SVC_LOW", "NaN")
	t.Setenv("SVC_HIGH", "NaN")
	var cfg struct {
		Low  float64 `mapstructure:"low" min:"0"`
		High float32 `mapstructure:"high" max:"1"`
	}
	err := Load("svc", &cfg)
	if err == nil || !strings.Contains(err.Error(), "SVC_LOW must be at least 0") || !strings.Contains(err.Error(), "SVC_HIGH must be at most 1") {
		t.Errorf("got %v", err)
	}
	var badTag struct {
		N float64 `max:"NaN"`
	}
	if err := Load("svc", &badTag); err == nil || !strings.Contains(err.Error(), "unusable max tag") {
		t.Errorf("got %v", err)
	}
}

// Rounded to float64 the value would equal the bound and pass.
func TestLoad_BoundsCheckTheExactJSONInteger(t *testing.T) {
	var cfg struct {
		ID int64 `mapstructure:"id" max:"9007199254740992"`
	}
	for value, ok := range map[string]bool{
		"9007199254740992": true, "9007199254740992.0": true, "9.007199254740992e15": true, "-9223372036854775808.0": true,
		"9007199254740993": false, "9007199254740993.0": false, "9007199254740993e0": false, "90071992547409930e-1": false,
	} {
		err := Load("svc", &cfg, WithConfigFile(writeFile(t, t.TempDir(), "c.json", `{"id": `+value+`}`)))
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok = %v", value, err, ok)
		}
	}
}

// Fields that keep the configured value as it is get ordinary float64 numbers, never an internal type.
func TestLoad_RoundedJSONFractionsAreFloat64(t *testing.T) {
	var cfg struct {
		Ratio float64        `mapstructure:"ratio"`
		Any   any            `mapstructure:"any"`
		Extra map[string]any `mapstructure:"extra"`
	}
	const n = "8.0000000000000001"
	body := `{"ratio": ` + n + `, "any": ` + n + `, "extra": {"n": ` + n + `, "deep": {"list": [` + n + `, "x"]}}}`
	if err := Load("svc", &cfg, WithConfigFile(writeFile(t, t.TempDir(), "c.json", body))); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"n": 8.0, "deep": map[string]any{"list": []any{8.0, "x"}}}
	if cfg.Ratio != 8 || cfg.Any != any(8.0) || !reflect.DeepEqual(cfg.Extra, want) {
		t.Errorf("got %#v", cfg)
	}
}

// An interface that already holds a value is decoded into the type of that value.
func TestLoad_RoundedJSONFractionsInPresetInterfaces(t *testing.T) {
	for name, tt := range map[string]struct {
		preset, want any // want nil = rejected
	}{
		"int":     {1, nil},
		"uint8":   {uint8(1), nil},
		"*int":    {new(int), nil},
		"float64": {1.0, 8.0},
		"nil":     {nil, 8.0},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := struct {
				N any `mapstructure:"n"`
			}{tt.preset}
			err := Load("svc", &cfg, WithConfigFile(writeFile(t, t.TempDir(), "c.json", `{"n": 8.0000000000000001}`)))
			if (err != nil) != (tt.want == nil) || (err == nil && cfg.N != tt.want) {
				t.Errorf("got %#v, %v; want %#v", cfg.N, err, tt.want)
			}
			var se *stderr.Error
			if err != nil && (!errors.As(err, &se) || len(se.Details) != 1 || se.Details[0].Field != "n" || se.Details[0].Tag != "type") {
				t.Errorf("got %+v, want one type problem on n", err)
			}
		})
	}
}

func TestLoad_NamesTheFieldBehindAPresetInterface(t *testing.T) {
	type section struct {
		Any  any   `mapstructure:"any"`
		List []any `mapstructure:"list"`
	}
	type config struct {
		Section  section  `mapstructure:"section"`
		Pointer  *section `mapstructure:"pointer"`
		Unset    *section `mapstructure:"unset"`
		Required string   `mapstructure:"required" required:"true"`
	}
	cfg := config{Section: section{Any: 1, List: []any{"x", 1}}, Pointer: &section{Any: uint8(1)}}
	const n = "8.0000000000000001"
	file := writeFile(t, t.TempDir(), "c.json", `{"section": {"any": `+n+`, "list": ["y", `+n+`]}, "pointer": {"any": `+n+`}, "unset": {"any": `+n+`}}`)
	var se *stderr.Error
	if err := Load("svc", &cfg, WithConfigFile(file)); !errors.As(err, &se) {
		t.Fatalf("got %v", err)
	}
	var fields []string
	for _, d := range se.Details {
		fields = append(fields, d.Field+" "+d.Tag)
	}
	if want := []string{"section.any type", "section.list type", "pointer.any type", "required required"}; !slices.Equal(fields, want) {
		t.Errorf("got %q, want %q", fields, want)
	}
}
