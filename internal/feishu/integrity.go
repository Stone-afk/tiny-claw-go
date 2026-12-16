package feishu

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Validate each JSON layer before encoding/json can replace malformed Unicode
// or merge repeated fields. json.Valid also bounds nesting and checks hex syntax.
func validPayload(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) || !pairedEscapes(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return uniqueFields(dec)
}

func pairedEscapes(raw []byte) bool {
	// In valid JSON each backslash starts an escape. Skip escaped backslashes
	// as a unit so literal text such as "\\ud800" stays literal.
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		unit, _ := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		i += 4
		if unit < 0xd800 || unit > 0xdfff {
			continue
		}
		if unit >= 0xdc00 || !bytes.HasPrefix(raw[i+1:], []byte("\\u")) {
			return false
		}
		low, _ := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}

// Token decodes escaped key names. Match case variants too, since the SDK
// unmarshals into Go structs with case-insensitive field matching.
func uniqueFields(dec *json.Decoder) bool {
	token, err := dec.Token()
	if err != nil {
		return false
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return true
	}
	seen := make(map[string]bool)
	for dec.More() {
		if token == json.Delim('{') {
			key, err := dec.Token()
			if err != nil {
				return false
			}
			name := strings.Map(foldKeyRune, key.(string))
			if seen[name] {
				return false
			}
			seen[name] = true
		}
		if !uniqueFields(dec) {
			return false
		}
	}
	_, err = dec.Token()
	return err == nil
}

// Use the smallest member of the Unicode simple-fold set, as encoding/json does.
func foldKeyRune(r rune) rune {
	for {
		next := unicode.SimpleFold(r)
		if next <= r {
			return next
		}
		r = next
	}
}
