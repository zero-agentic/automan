package schema

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unsafe"
)

// The JavaScript values a JSON value is in Go: the helpers below give Go
// values JavaScript's typeof, ===, String() and Number().

// isObject reports whether v is a JSON object.
func isObject(v any) (map[string]any, bool) {
	o, ok := v.(map[string]any)
	return o, ok
}

// isArray reports whether v is an array: []any, or another slice but bytes
// (a []string written in Go code), copied into an []any.
func isArray(v any) ([]any, bool) {
	switch a := v.(type) {
	case []any:
		return a, true
	case nil, string, bool, float64, map[string]any, []byte:
		return nil, false
	}
	r := reflect.ValueOf(v)
	if r.Kind() != reflect.Slice {
		return nil, false
	}
	out := make([]any, r.Len())
	for i := range out {
		out[i] = r.Index(i).Interface()
	}
	return out, true
}

// toNumber is v as a number, when it is one: any Go integer or float, or a
// json.Number.
func toNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case int16:
		return float64(n), true
	case int8:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint8:
		return float64(n), true
	case float32:
		return float64(n), true
	case json.Number:
		f, err := strconv.ParseFloat(string(n), 64)
		return f, err == nil || isRangeError(err)
	}
	return 0, false
}

func isRangeError(err error) bool {
	e, ok := err.(*strconv.NumError)
	return ok && e.Err == strconv.ErrRange
}

func isFinite(f float64) bool { return !math.IsInf(f, 0) && !math.IsNaN(f) }

func isInteger(f float64) bool { return isFinite(f) && f == math.Trunc(f) }

// same is JavaScript's ===: numbers by value, objects and arrays by
// identity.
func same(a, b any) bool {
	if x, ok := toNumber(a); ok {
		y, ok := toNumber(b)
		return ok && x == y
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case map[string]any:
		y, ok := b.(map[string]any)
		return ok && mapPointer(x) == mapPointer(y)
	case []any:
		y, ok := b.([]any)
		return ok && len(x) == len(y) && unsafe.SliceData(x) == unsafe.SliceData(y)
	}
	return false
}

// objectIs is JavaScript's Object.is: same, with NaN equal to itself.
func objectIs(a, b any) bool {
	if x, ok := toNumber(a); ok && math.IsNaN(x) {
		y, ok := toNumber(b)
		return ok && math.IsNaN(y)
	}
	return same(a, b)
}

type mapIdentity struct{ p unsafe.Pointer }

type sliceIdentity struct {
	p unsafe.Pointer
	n int
}

// valueKey is v as a key of a Go map, equal where objectIs is: numbers as
// float64, objects and arrays by identity.
func valueKey(v any) any {
	if n, ok := toNumber(v); ok {
		if math.IsNaN(n) {
			return "\x00NaN"
		}
		return n
	}
	switch x := v.(type) {
	case nil, string, bool:
		return x
	case map[string]any:
		return mapIdentity{mapPointer(x)}
	case []any:
		return sliceIdentity{unsafe.Pointer(unsafe.SliceData(x)), len(x)}
	}
	if reflect.TypeOf(v).Comparable() {
		return v
	}
	switch r := reflect.ValueOf(v); r.Kind() {
	case reflect.Map, reflect.Slice, reflect.Func:
		return mapIdentity{r.UnsafePointer()}
	}
	// A value without an identity equals no other.
	return new(byte)
}

// mapPointer is the identity of a map: what a JavaScript object's is.
func mapPointer(m map[string]any) unsafe.Pointer {
	return reflect.ValueOf(m).UnsafePointer()
}

// sortedKeys are the keys of m in order: Go maps keep no insertion order,
// so every walk whose order shows goes by name.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func hasOwn(m map[string]any, k string) bool {
	_, ok := m[k]
	return ok
}

// stringify is JSON.stringify(v).
func stringify(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// numberString is String(f), JavaScript's Number#toString.
func numberString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	abs := math.Abs(f)
	format := byte('f')
	if abs < 1e-6 || abs >= 1e21 {
		format = 'e'
	}
	b := strconv.AppendFloat(nil, f, format, -1, 64)
	if format == 'e' {
		// e-07 is e-7 in JavaScript.
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return string(b)
}

// valueString is String(v) for a number, a string or a boolean.
func valueString(v any) string {
	if n, ok := toNumber(v); ok {
		return numberString(n)
	}
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return "null"
	}
	return stringify(v)
}

// jsWhitespace is what String#trim removes: WhiteSpace and LineTerminator.
func jsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string { return strings.TrimFunc(s, jsWhitespace) }

// stringToNumber is Number(s), JavaScript's ToNumber of a string.
func stringToNumber(s string) float64 {
	s = jsTrim(s)
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			f := 0.0
			for _, c := range s[2:] {
				d := digitValue(c)
				if d < 0 || d >= base {
					return math.NaN()
				}
				f = f*float64(base) + float64(d)
			}
			return f
		}
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if !decimalLiteral(s) {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !isRangeError(err) {
		return math.NaN()
	}
	return f
}

func digitValue(c rune) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}

// decimalLiteral reports whether s is a StrDecimalLiteral without
// Infinity: [+-] digits [. digits] [e [+-] digits], or [+-] . digits ….
func decimalLiteral(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		exp := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			exp++
		}
		if exp == 0 {
			return false
		}
	}
	return i == len(s)
}
