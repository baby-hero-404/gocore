package env

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/spf13/viper"
)

// Load reads configuration from files and environment variables into target.
// It automatically binds nested struct keys so environment variables override file settings.
//
// It then validates the result and reports every problem at once, naming the environment variable:
//   - `required:"true"` or `validate:"required"`: the field must not be its zero value;
//   - `min:"1"`, `max:"65535"`: inclusive bounds for numbers and time.Duration (`min:"1s"`).
//
// A number that does not fit its field (257 in a uint8, -1 in a uint, 80.5 in an int) is an error.
//
// Values already in target act as defaults: a field keeps its value when no source sets it.
// An environment variable set to an empty string counts as unset unless WithAllowEmpty is given.
//
// A struct type may contain itself through a pointer (Next *Config). The nested values are read from the
// config file; an environment variable only overrides those that the file sets.
//
// Errors never contain configuration values, which may be secrets. A value that cannot be decoded and a
// file that cannot be parsed are therefore reported without the underlying error.
func Load(prefix string, target any, opts ...Option) error {
	if target == nil {
		return stderr.NewBadRequest("configuration target cannot be nil")
	}

	val := reflect.ValueOf(target)
	if val.Kind() != reflect.Pointer || val.Elem().Kind() != reflect.Struct {
		return stderr.NewBadRequest("configuration target must be a pointer to a struct")
	}

	o := &options{
		prefix: prefix,
	}
	for _, opt := range opts {
		opt(o)
	}

	// 1. Optionally parse .env file
	if o.envFile != "" {
		if err := loadDotEnv(o.envFile, o.allowEmpty); err != nil && !os.IsNotExist(err) {
			return stderr.Wrap(stderr.CodeInvalidParam, err, fmt.Sprintf("failed to read env file: %s", o.envFile))
		}
	}

	v := viper.NewWithOptions(viper.WithDecoderRegistry(decoders{viper.NewCodecRegistry()}))

	if o.prefix != "" {
		v.SetEnvPrefix(strings.ToUpper(o.prefix))
	}
	v.SetEnvKeyReplacer(envKeyReplacer)
	v.AllowEmptyEnv(o.allowEmpty)
	v.AutomaticEnv()

	// 2. Configure file sources if provided
	if o.configFile != "" {
		v.SetConfigFile(o.configFile)
	} else {
		if o.configName != "" {
			v.SetConfigName(o.configName)
		}
		if o.configType != "" {
			v.SetConfigType(o.configType)
		}
		for _, p := range o.configPaths {
			v.AddConfigPath(p)
		}
	}

	// 3. Bind all struct keys recursively so Viper recognizes env vars even without a file
	fields := leafFields(nil, nil, nil, val.Elem().Type())
	for _, f := range fields {
		_ = v.BindEnv(f.key)
	}

	// 4. Read config file if specified/found
	if o.configFile != "" || (o.configName != "" && len(o.configPaths) > 0) {
		if err := v.ReadInConfig(); err != nil {
			// Parser errors quote the file's content, so they are not attached.
			var parseErr viper.ConfigParseError
			if errors.As(err, &parseErr) {
				return stderr.New(stderr.CodeInvalidParam, fmt.Sprintf("failed to parse config file: %s", v.ConfigFileUsed()))
			}
			// If a specific config file was requested and not found, report error
			if o.configFile != "" {
				return stderr.Wrap(stderr.CodeInvalidParam, err, fmt.Sprintf("failed to read config file: %s", o.configFile))
			}
			// If looking by path and not found, only report if it wasn't a ConfigFileNotFoundError
			var notFound viper.ConfigFileNotFoundError
			if !errors.As(err, &notFound) {
				return stderr.Wrap(stderr.CodeInvalidParam, err, "failed to read config file")
			}
		}
	}

	// 5. Unmarshal into target. On failure the other fields are still decoded, so they can be validated.
	decodeErr := v.Unmarshal(target, strictNumbers)
	var undecodable []stderr.FieldError
	skip := map[string]bool{}
	decoded := val
	if decodeErr != nil {
		decoded = withSections(v, val.Elem())
		undecodable = undecodableFields(v, o.prefix, fields, val.Elem())
		for _, f := range undecodable {
			skip[f.Field] = true
		}
	}

	// 6. Validate required fields and bounds
	var validationErrors []stderr.FieldError
	validateFields(decoded.Elem(), o.prefix, "", skip, &validationErrors)

	if decodeErr != nil {
		// Decoder errors can quote parts of a value, so decodeErr is not attached.
		summary := "failed to read configuration"
		if len(undecodable) == 0 {
			summary += ": a value does not fit the target struct"
		}
		details := append(undecodable, validationErrors...)
		return stderr.New(stderr.CodeInvalidParam, withMessages(summary, details)).WithDetails(details...)
	}

	if len(validationErrors) > 0 {
		return stderr.NewValidation(withMessages("configuration validation failed", validationErrors), validationErrors...).
			WithKey("config_validation_failed")
	}

	return nil
}

var envKeyReplacer = strings.NewReplacer(".", "_", "-", "_")

// envName returns the environment variable that sets the configuration key.
func envName(prefix, key string) string {
	if prefix != "" {
		key = prefix + "_" + key
	}
	return envKeyReplacer.Replace(strings.ToUpper(key))
}

// leafField is a configuration value: a struct field that is not itself a nested struct.
type leafField struct {
	key   string // dotted path, e.g. "database.host"
	index []int  // path for reflect.Value.FieldByIndex
	typ   reflect.Type
}

// leafFields lists the values of struct type t recursively, so Viper can bind an environment variable
// to each of them even without a config file. It does not enter a struct type that is one of its own
// parents: such a type (Next *Config) has no end.
func leafFields(parentParts []string, parentIndex []int, parentTypes []reflect.Type, t reflect.Type) []leafField {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if slices.Contains(parentTypes, t) {
		return nil
	}
	parentTypes = append(slices.Clone(parentTypes), t)
	var out []leafField
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		key := fieldTagKey(field)
		if key == "-" {
			continue
		}

		parts := append(slices.Clone(parentParts), key)
		index := append(slices.Clone(parentIndex), i)
		fieldType := field.Type
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}

		if fieldType.Kind() == reflect.Struct {
			out = append(out, leafFields(parts, index, parentTypes, fieldType)...)
		} else {
			out = append(out, leafField{key: strings.Join(parts, "."), index: index, typ: fieldType})
		}
	}
	return out
}

// undecodableFields finds which fields made Unmarshal fail by decoding them one at a time, and which
// nested structs the config file sets to a single value. The value is left out of the message because
// it may be a secret. Each field starts from its value in target, because an interface decides by the
// value it holds what it accepts.
func undecodableFields(v *viper.Viper, prefix string, fields []leafField, target reflect.Value) []stderr.FieldError {
	var out []stderr.FieldError
	seen := map[string]bool{}
	for _, f := range fields {
		for i, r := range f.key {
			section := f.key[:i]
			if r != '.' || seen[section] {
				continue
			}
			seen[section] = true
			if value := v.Get(section); v.InConfig(section) && value != nil && reflect.TypeOf(value).Kind() != reflect.Map {
				out = append(out, stderr.FieldError{Field: section, Message: section + " must be a section, not a single value", Tag: "type"})
			}
		}
		probe, typ := reflect.New(f.typ), f.typ
		if preset, err := target.FieldByIndexErr(f.index); err == nil { // fails below a nil *struct
			if preset = reflect.Indirect(preset); preset.IsValid() {
				probe.Elem().Set(preset)
			}
		}
		if typ.Kind() == reflect.Interface && !probe.Elem().IsNil() {
			typ = probe.Elem().Elem().Type()
		}
		if err := v.UnmarshalKey(f.key, probe.Interface(), strictNumbers); err != nil {
			out = append(out, stderr.FieldError{
				Field:   f.key,
				Message: fmt.Sprintf("%s must be a valid %s", envName(prefix, f.key), typ),
				Tag:     "type",
			})
		}
	}
	return out
}

// withMessages appends the field messages to summary, so printing the error is enough to fix it.
func withMessages(summary string, details []stderr.FieldError) string {
	if len(details) == 0 {
		return summary
	}
	messages := make([]string, len(details))
	for i, d := range details {
		messages[i] = d.Message
	}
	return summary + ": " + strings.Join(messages, "; ")
}
