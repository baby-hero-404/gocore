package iam

import (
	"bytes"
	"encoding/json"
	"strings"
)

// userID returns the user id from the first of the named members of a JSON object that holds one: a
// non-blank string, or an integer, returned digit for digit so that ids above 2^53 stay distinct.
// Fractions, exponents and other types are not ids. It returns "" when no member holds an id or
// object is not a JSON object.
func userID(object []byte, names ...string) string {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(object, &members); err != nil {
		return ""
	}
	for _, name := range names {
		decoder := json.NewDecoder(bytes.NewReader(members[name]))
		decoder.UseNumber()
		var value any
		_ = decoder.Decode(&value) // fails only for a missing member, which leaves value nil
		switch id := value.(type) {
		case string:
			if strings.TrimSpace(id) != "" {
				return id
			}
		case json.Number:
			if !strings.ContainsAny(id.String(), ".eE") {
				return id.String()
			}
		}
	}
	return ""
}
