package env

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"strings"

	"github.com/spf13/viper"
)

// decoders is viper's decoder registry with a JSON decoder that keeps large integers exact.
type decoders struct{ viper.DecoderRegistry }

func (d decoders) Decoder(format string) (viper.Decoder, error) {
	if strings.EqualFold(format, "json") {
		return exactJSON{}, nil
	}
	return d.DecoderRegistry.Decoder(format)
}

type exactJSON struct{}

// roundedFloat is a JSON number that is not whole but becomes whole as a float64, such as
// 8.0000000000000001. strictNumbers keeps it out of integer fields and turns it into a float64 elsewhere.
type roundedFloat float64

// Decode reads numbers as float64, as encoding/json does, except whole numbers from 2^53 up, which float64
// may round: those become int64 or uint64 when they fit, also when written as 9007199254740993.0.
// A fraction that float64 rounds to a whole number becomes a roundedFloat.
func (exactJSON) Decode(b []byte, v map[string]any) error {
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	var exact map[string]any
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err := decoder.Decode(&exact); err != nil {
		return err
	}
	for key, value := range exact {
		v[key] = resolveNumbers(value)
	}
	return nil
}

func resolveNumbers(value any) any {
	switch t := value.(type) {
	case map[string]any:
		for key, item := range t {
			t[key] = resolveNumbers(item)
		}
	case []any:
		for i, item := range t {
			t[i] = resolveNumbers(item)
		}
	case json.Number:
		f, _ := t.Float64() // in range: json.Unmarshal accepted it
		if f != math.Trunc(f) {
			return f
		}
		r, ok := new(big.Rat).SetString(t.String()) // fails on an extreme exponent, as in 1e-9999999
		switch {
		case !ok || !r.IsInt():
			return roundedFloat(f)
		case math.Abs(f) >= maxExactFloat:
			switch n := r.Num(); {
			case n.IsInt64():
				return n.Int64()
			case n.IsUint64():
				return n.Uint64()
			}
		}
		return f
	}
	return value
}
