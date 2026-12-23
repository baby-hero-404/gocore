package env

import (
	"errors"
	"maps"
	"math"
	"reflect"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

// strictNumbers makes decoding fail on a number the field cannot hold. By default the decoder converts
// it silently (257 becomes 1 in a uint8), so min and max would check a value nobody configured.
func strictNumbers(c *mapstructure.DecoderConfig) {
	c.DecodeHook = mapstructure.ComposeDecodeHookFunc(c.DecodeHook, jsonTagKeys, func(from, to reflect.Value) (any, error) {
		if !numberFits(from, to) {
			return nil, errors.New("number does not fit the field")
		}
		if to.Kind() == reflect.Interface && to.IsNil() { // otherwise the value it holds is the next target
			return plainFloats(from.Interface()), nil
		}
		return from.Interface(), nil
	})
}

// jsonTagKeys makes the decoder find the values of fields that have a json but no mapstructure tag: it only
// knows mapstructure tags and field names, while env variables are bound to the json name. A key equal to
// the field name still works; the json name wins when both are set.
func jsonTagKeys(from, to reflect.Value) (any, error) {
	section, ok := from.Interface().(map[string]any)
	if !ok || to.Kind() != reflect.Struct {
		return from.Interface(), nil
	}
	renamed := maps.Clone(section)
	for i := range to.NumField() {
		field := to.Type().Field(i)
		name := jsonName(field)
		if !field.IsExported() || name == "" || name == "-" || field.Tag.Get("mapstructure") != "" || strings.EqualFold(name, field.Name) {
			continue
		}
		for key, value := range section {
			if strings.EqualFold(key, name) {
				delete(renamed, key)
				renamed[field.Name] = value
			}
		}
	}
	return renamed, nil
}

// plainFloats returns value with every roundedFloat in it as a float64, for a target that keeps the
// configured value as it is, such as a map[string]any. value itself is not changed.
func plainFloats(value any) any {
	switch t := value.(type) {
	case roundedFloat:
		return float64(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for key, item := range t {
			out[key] = plainFloats(item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = plainFloats(item)
		}
		return out
	}
	return value
}

// maxExactFloat is 2^53. From there on a float64 may be the rounded form of another integer.
const maxExactFloat = 1 << 53

// numberFits reports whether to can hold the number from without wrapping or losing a fraction. It is
// true when either of them is not a number; strings are range-checked by the decoder itself. A float of
// 2^53 or more does not fit an integer, because the configured value may have been a different one.
func numberFits(from, to reflect.Value) bool {
	switch {
	case (to.CanInt() || to.CanUint()) && from.Type() == reflect.TypeFor[roundedFloat]():
		return false
	case to.CanInt():
		switch {
		case from.CanInt():
			return !to.OverflowInt(from.Int())
		case from.CanUint():
			return from.Uint() <= math.MaxInt64 && !to.OverflowInt(int64(from.Uint())) //nolint:gosec // range checked on the left
		case from.CanFloat():
			f := from.Float()
			return f == math.Trunc(f) && math.Abs(f) < maxExactFloat && !to.OverflowInt(int64(f))
		}
	case to.CanUint():
		switch {
		case from.CanInt():
			return from.Int() >= 0 && !to.OverflowUint(uint64(from.Int())) //nolint:gosec // range checked on the left
		case from.CanUint():
			return !to.OverflowUint(from.Uint())
		case from.CanFloat():
			f := from.Float()
			return f == math.Trunc(f) && f >= 0 && f < maxExactFloat && !to.OverflowUint(uint64(f))
		}
	case to.CanFloat() && from.CanFloat():
		return !to.OverflowFloat(from.Float())
	}
	return true
}

// withSections returns a pointer to a copy of struct val in which every nil *struct that a source sets
// is allocated, and decodes v into it. The decoder leaves such a pointer nil when one of its fields
// fails, which would hide the other fields from validation. val itself is not changed.
func withSections(v *viper.Viper, val reflect.Value) reflect.Value {
	scratch := reflect.New(val.Type())
	scratch.Elem().Set(val)
	allocateSections(v, scratch.Elem(), "")
	_ = v.Unmarshal(scratch.Interface(), strictNumbers) // fails like the first decode, already reported
	return scratch
}

func allocateSections(v *viper.Viper, val reflect.Value, parentPath string) {
	for i := 0; i < val.NumField(); i++ {
		field := val.Type().Field(i)
		key := fieldTagKey(field)
		if !field.IsExported() || key == "-" {
			continue
		}
		path := parentPath + key
		section := val.Field(i)
		if section.Kind() == reflect.Pointer && section.Type().Elem().Kind() == reflect.Struct {
			if section.IsNil() && !sectionIsSet(v, path, section.Type()) {
				continue
			}
			fresh := reflect.New(section.Type().Elem())
			if !section.IsNil() {
				fresh.Elem().Set(section.Elem())
			}
			section.Set(fresh)
			section = fresh.Elem()
		}
		if section.Kind() == reflect.Struct {
			allocateSections(v, section, path+".")
		}
	}
}

// sectionIsSet reports whether a source sets any value of the nested struct type t at path.
func sectionIsSet(v *viper.Viper, path string, t reflect.Type) bool {
	for _, f := range leafFields([]string{path}, nil, nil, t) {
		if v.IsSet(f.key) {
			return true
		}
	}
	return false
}
