package env

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/baby-hero-404/gocore/stderr"
)

// validateFields checks the required, min and max tags of struct val and its nested structs. Keys in
// skip, which already failed to decode, are left out.
func validateFields(val reflect.Value, prefix, parentPath string, skip map[string]bool, errorsList *[]stderr.FieldError) {
	if val.Kind() == reflect.Pointer {
		if val.IsNil() {
			return
		}
		val = val.Elem()
	}
	if val.Kind() != reflect.Struct {
		return
	}

	t := val.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		key := fieldTagKey(field)
		if key == "-" {
			continue
		}

		fieldPath := key
		if parentPath != "" {
			fieldPath = parentPath + "." + key
		}

		if skip[fieldPath] {
			continue
		}

		fieldVal := val.Field(i)
		isRequired := field.Tag.Get("required") == "true" || field.Tag.Get("validate") == "required"

		if isRequired && isZeroValue(fieldVal) {
			*errorsList = append(*errorsList, stderr.FieldError{
				Field:   fieldPath,
				Message: envName(prefix, fieldPath) + " is required",
				Tag:     "required",
			})
		} else {
			*errorsList = append(*errorsList, boundErrors(field, fieldVal, prefix, fieldPath)...)
		}

		// Recurse into nested structs
		if fieldVal.Kind() == reflect.Struct || (fieldVal.Kind() == reflect.Pointer && !fieldVal.IsNil() && fieldVal.Elem().Kind() == reflect.Struct) {
			validateFields(fieldVal, prefix, fieldPath, skip, errorsList)
		}
	}
}

// boundErrors checks val against the field's min and max tags.
func boundErrors(field reflect.StructField, val reflect.Value, prefix, path string) []stderr.FieldError {
	var out []stderr.FieldError
	for _, tag := range []string{"min", "max"} {
		bound, ok := field.Tag.Lookup(tag)
		if !ok || (val.Kind() == reflect.Pointer && val.IsNil()) {
			continue
		}
		number := reflect.Indirect(val)
		order, err := compareToBound(number, bound)
		if number.CanFloat() && math.IsNaN(number.Float()) && tag == "max" {
			order = 1 // cmp.Compare sorts NaN below every number, but it is within no bound
		}
		var message string
		switch {
		case err != nil:
			message = fmt.Sprintf("%s has an unusable %s tag %q: %v", envName(prefix, path), tag, bound, err)
		case tag == "min" && order < 0:
			message = fmt.Sprintf("%s must be at least %s", envName(prefix, path), bound)
		case tag == "max" && order > 0:
			message = fmt.Sprintf("%s must be at most %s", envName(prefix, path), bound)
		default:
			continue
		}
		out = append(out, stderr.FieldError{Field: path, Message: message, Tag: tag})
	}
	return out
}

// compareToBound returns -1, 0 or 1 as val is below, equal to or above bound.
func compareToBound(val reflect.Value, bound string) (int, error) {
	if val.Type() == reflect.TypeFor[time.Duration]() {
		b, err := time.ParseDuration(bound)
		return cmp.Compare(time.Duration(val.Int()), b), err
	}
	switch {
	case val.CanInt():
		b, err := strconv.ParseInt(bound, 10, 64)
		return cmp.Compare(val.Int(), b), err
	case val.CanUint():
		b, err := strconv.ParseUint(bound, 10, 64)
		return cmp.Compare(val.Uint(), b), err
	case val.CanFloat():
		b, err := strconv.ParseFloat(bound, val.Type().Bits()) // at the field's precision, so float32(0.1) equals "0.1"
		if err == nil && math.IsNaN(b) {
			err = errors.New("not a number")
		}
		return cmp.Compare(val.Float(), b), err
	default:
		return 0, fmt.Errorf("%s has no bounds", val.Type())
	}
}

func fieldTagKey(field reflect.StructField) string {
	if tag := field.Tag.Get("mapstructure"); tag != "" {
		return strings.Split(tag, ",")[0]
	}
	if name := jsonName(field); name != "" {
		return name
	}
	return strings.ToLower(field.Name)
}

// jsonName returns the name in the field's json tag, or "" if it has none.
func jsonName(field reflect.StructField) string {
	return strings.Split(field.Tag.Get("json"), ",")[0]
}

func isZeroValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.String:
		return strings.TrimSpace(v.String()) == ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	default:
		return reflect.DeepEqual(v.Interface(), reflect.Zero(v.Type()).Interface())
	}
}
