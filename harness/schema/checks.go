package schema

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Check factories: each returns a closure that captures only its arguments,
// never the compiler, so a compiled schema keeps no compile-time state
// alive.

var (
	always    Check = func(any) bool { return true }
	never     Check = func(any) bool { return false }
	isString  Check = func(v any) bool { _, ok := v.(string); return ok }
	isNumber  Check = func(v any) bool { n, ok := toNumber(v); return ok && isFinite(n) }
	isInt     Check = func(v any) bool { n, ok := toNumber(v); return ok && isInteger(n) }
	isBoolean Check = func(v any) bool { _, ok := v.(bool); return ok }
	isNull    Check = func(v any) bool { return v == nil }
	isArrayC  Check = func(v any) bool { _, ok := isArray(v); return ok }
	isObjectC Check = func(v any) bool { _, ok := isObject(v); return ok }
)

// typeChecks are the checks of the type names. A number is finite, as in
// TypeBox: JSON has no NaN or Infinity, so only a value built in code can
// be one.
var typeChecks = map[string]Check{
	"string":  isString,
	"number":  isNumber,
	"integer": isInt,
	"boolean": isBoolean,
	"null":    isNull,
	"array":   isArrayC,
	"object":  isObjectC,
}

// Whether a combined object or array check also checks the type: not at
// all, strictly, or passing other types.
const (
	guardNone = iota
	guardStrict
	guardLoose
)

// and is all of parts.
func and(parts []Check) Check {
	switch len(parts) {
	case 0:
		return always
	case 1:
		return parts[0]
	case 2:
		a, b := parts[0], parts[1]
		return func(v any) bool { return a(v) && b(v) }
	}
	return func(v any) bool {
		for _, p := range parts {
			if !p(v) {
				return false
			}
		}
		return true
	}
}

// checkSlot holds a check whose implementation is set later.
type checkSlot struct{ check Check }

// indirect is the indirection a recursive reference goes through.
func indirect(slot *checkSlot) Check {
	return func(v any) bool { return slot.check(v) }
}

// dynamicScope is the stack of schema resources a check runs in, for
// $dynamicRef.
type dynamicScope struct{ uris []string }

// scopedCheck is check with uri pushed onto the dynamic scope while it runs
// (only for schemas with $dynamicRef).
func scopedCheck(scope *dynamicScope, uri string, check Check) Check {
	return func(v any) bool {
		scope.uris = append(scope.uris, uri)
		ok := check(v)
		scope.uris = scope.uris[:len(scope.uris)-1]
		return ok
	}
}

// typeCheck is any of the named types.
func typeCheck(types []any) Check {
	if len(types) == 1 {
		if t, ok := types[0].(string); ok {
			if c, ok := typeChecks[t]; ok {
				return c
			}
		}
		return never
	}
	mask := typeMask(types)
	return func(v any) bool { return typeBits(v)&mask != 0 }
}

var typeBitsOf = map[string]int{
	"string":  1,
	"number":  2,
	"integer": 4,
	"boolean": 8,
	"null":    16,
	"array":   32,
	"object":  64,
}

// typeMask is the bits of the named types; unknown names add none.
func typeMask(types []any) int {
	mask := 0
	for _, t := range types {
		if s, ok := t.(string); ok {
			mask |= typeBitsOf[s]
		}
	}
	return mask
}

// typeBits are the type bits of v: an integer has the bits of number and
// integer; NaN and Infinity have neither.
func typeBits(v any) int {
	if n, ok := toNumber(v); ok {
		if isInteger(n) {
			return 6
		}
		if isFinite(n) {
			return 2
		}
		return 0
	}
	switch v.(type) {
	case string:
		return 1
	case bool:
		return 8
	case nil:
		return 16
	case map[string]any:
		return 64
	}
	if _, ok := isArray(v); ok {
		return 32
	}
	return 0
}

// codePoints is the number of Unicode code points of s: JSON Schema string
// lengths count code points.
func codePoints(s string) int { return utf8.RuneCountInString(s) }

func lengthOk(s string, min, max float64) bool {
	n := float64(codePoints(s))
	return n >= min && n <= max
}

// stringCheck is the string keywords: length bounds, pattern and format.
func stringCheck(strict bool, min, max float64, re *regexp.Regexp, format FormatCheck) Check {
	return func(v any) bool {
		s, ok := v.(string)
		if !ok {
			return !strict
		}
		return lengthOk(s, min, max) && (re == nil || re.MatchString(s)) && (format == nil || format(s))
	}
}

// numberCheck is the number keywords. mode: 0 passes other types, 1
// requires a number, 2 an integer.
func numberCheck(mode int, min, max, xmin, xmax float64, multipleOf *float64) Check {
	return func(v any) bool {
		n, ok := toNumber(v)
		if !ok {
			return mode == 0
		}
		if mode != 0 && !isFinite(n) {
			return false
		}
		if mode == 2 && !isInteger(n) {
			return false
		}
		return n >= min && n <= max && n > xmin && n < xmax && (multipleOf == nil || isMultiple(n, *multipleOf))
	}
}

// isMultiple reports whether v is a multiple of d, exactly for decimals:
// 0.0075 / 0.0001 is 74.99999999999999 in floating point.
func isMultiple(v, d float64) bool {
	q := v / d
	if isInteger(q) {
		return true
	}
	if !isFinite(q) {
		return math.Mod(v, d) == 0
	}
	vc, ve := decimal(v)
	dc, de := decimal(d)
	r := new(big.Int)
	if ve >= de {
		r.Mul(vc, pow10(ve-de))
		return r.Rem(r, dc).Sign() == 0
	}
	return r.Rem(vc, new(big.Int).Mul(dc, pow10(de-ve))).Sign() == 0
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// decimal is x as digits and a power of ten.
func decimal(x float64) (*big.Int, int) {
	mantissa, exponent, _ := strings.Cut(numberString(math.Abs(x)), "e")
	exp := 0
	if exponent != "" {
		exp, _ = strconv.Atoi(exponent)
	}
	fraction := 0
	if point := strings.IndexByte(mantissa, '.'); point >= 0 {
		fraction = len(mantissa) - point - 1
	}
	digits, _ := new(big.Int).SetString(strings.Replace(mantissa, ".", "", 1), 10)
	return digits, exp - fraction
}

// guardObject is inner for objects; other values pass unless strict.
func guardObject(inner Check, strict bool) Check {
	if strict {
		return func(v any) bool { _, ok := isObject(v); return ok && inner(v) }
	}
	return func(v any) bool { _, ok := isObject(v); return !ok || inner(v) }
}

// guardArray is inner for arrays; other values pass unless strict.
func guardArray(inner Check, strict bool) Check {
	if strict {
		return func(v any) bool { _, ok := isArray(v); return ok && inner(v) }
	}
	return func(v any) bool { _, ok := isArray(v); return !ok || inner(v) }
}

// objectEntry is a declared property of an object check.
type objectEntry struct {
	key      string
	check    Check
	required bool
}

// declaredObject is an object with declared properties, each of the value's
// keys found among them; closed rejects any other key.
func declaredObject(entries []objectEntry, requiredCount int, closed bool, guard int) Check {
	index := make(map[string]int, len(entries))
	for i, e := range entries {
		index[e.key] = i
	}
	return func(v any) bool {
		o, ok := isObject(v)
		if guard != guardNone && !ok {
			return guard == guardLoose
		}
		required := 0
		for k, x := range o {
			i, ok := index[k]
			if !ok {
				if closed {
					return false
				}
				continue
			}
			if !entries[i].check(x) {
				return false
			}
			if entries[i].required {
				required++
			}
		}
		return required == requiredCount
	}
}

// patternCheck is a patternProperties entry.
type patternCheck struct {
	re    *regexp.Regexp
	check Check
}

// openObject is an object with declared properties, required keys not
// declared, pattern properties and additional properties.
func openObject(entries []objectEntry, keys, extraRequired []string, patterns []patternCheck, additional Check, guard int) Check {
	var known map[string]bool
	if len(patterns) > 0 || additional != nil {
		known = make(map[string]bool, len(keys))
		for _, k := range keys {
			known[k] = true
		}
	}
	return func(v any) bool {
		o, ok := isObject(v)
		if guard != guardNone && !ok {
			return guard == guardLoose
		}
		for _, e := range entries {
			x, ok := o[e.key]
			if !ok {
				if e.required {
					return false
				}
				continue
			}
			if !e.check(x) {
				return false
			}
		}
		for _, k := range extraRequired {
			if !hasOwn(o, k) {
				return false
			}
		}
		if known == nil {
			return true
		}
		for k, x := range o {
			matched := known[k]
			for _, p := range patterns {
				if p.re.MatchString(k) {
					matched = true
					if !p.check(x) {
						return false
					}
				}
			}
			if !matched && additional != nil && !additional(x) {
				return false
			}
		}
		return true
	}
}

// propertyNamesCheck: every property name passes check (v is an object).
func propertyNamesCheck(check Check) Check {
	return func(v any) bool {
		o, _ := isObject(v)
		for k := range o {
			if !check(k) {
				return false
			}
		}
		return true
	}
}

// propertyCountCheck is minProperties and maxProperties (v is an object).
func propertyCountCheck(min, max float64) Check {
	return func(v any) bool {
		o, _ := isObject(v)
		n := float64(len(o))
		return n >= min && n <= max
	}
}

type dependentRequired struct {
	key  string
	list []any
}

// dependentRequiredCheck is dependentRequired (v is an object).
func dependentRequiredCheck(entries []dependentRequired) Check {
	return func(v any) bool {
		o, _ := isObject(v)
		for _, e := range entries {
			if !hasOwn(o, e.key) {
				continue
			}
			for _, r := range e.list {
				if !hasOwn(o, valueString(r)) {
					return false
				}
			}
		}
		return true
	}
}

type dependentSchema struct {
	key   string
	check Check
}

// dependentSchemasCheck is dependentSchemas (v is an object).
func dependentSchemasCheck(entries []dependentSchema) Check {
	return func(v any) bool {
		o, _ := isObject(v)
		for _, e := range entries {
			if hasOwn(o, e.key) && !e.check(v) {
				return false
			}
		}
		return true
	}
}

// listCheck is the common array: guard, length bounds, prefix items and the
// items after them, in one closure.
func listCheck(guard int, min, max float64, prefix []Check, rest Check) Check {
	n := len(prefix)
	return func(v any) bool {
		a, ok := isArray(v)
		if !ok {
			return guard == guardLoose
		}
		length := float64(len(a))
		if length < min || length > max {
			return false
		}
		for i := 0; i < len(a) && i < n; i++ {
			if !prefix[i](a[i]) {
				return false
			}
		}
		if rest == nil {
			return true
		}
		for i := n; i < len(a); i++ {
			if !rest(a[i]) {
				return false
			}
		}
		return true
	}
}

// itemsCheck is prefix items and the items after them (v is an array).
func itemsCheck(prefix []Check, rest Check) Check {
	return listCheck(guardNone, 0, math.Inf(1), prefix, rest)
}

// lengthCheck is minItems and maxItems (v is an array).
func lengthCheck(min, max float64) Check {
	return func(v any) bool {
		a, _ := isArray(v)
		n := float64(len(a))
		return n >= min && n <= max
	}
}

// containsCheck is contains with its bounds (v is an array).
func containsCheck(check Check, min, max float64) Check {
	return func(v any) bool {
		a, _ := isArray(v)
		n := 0.0
		for _, x := range a {
			if check(x) {
				if n++; n > max {
					return false
				}
			}
		}
		return n >= min
	}
}

// uniqueCheck is uniqueItems (v is an array).
func uniqueCheck(v any) bool {
	a, _ := isArray(v)
	for i := 1; i < len(a); i++ {
		for j := 0; j < i; j++ {
			if deepEqual(a[i], a[j]) {
				return false
			}
		}
	}
	return true
}

func isPrimitive(v any) bool {
	if _, ok := isObject(v); ok {
		return false
	}
	_, ok := isArray(v)
	return !ok
}

// enumCheck is enum: up to 8 primitives by a scan, more by a set, objects
// and arrays by deep equality.
func enumCheck(values []any) Check {
	var primitives, objects []any
	for _, x := range values {
		if isPrimitive(x) {
			primitives = append(primitives, x)
		} else {
			objects = append(objects, x)
		}
	}
	if len(objects) == 0 && len(primitives) <= 8 {
		return func(v any) bool {
			for _, p := range primitives {
				if same(p, v) {
					return true
				}
			}
			return false
		}
	}
	set := make(map[any]bool, len(primitives))
	for _, p := range primitives {
		set[valueKey(p)] = true
	}
	return func(v any) bool {
		if isPrimitive(v) {
			return set[valueKey(v)]
		}
		for _, o := range objects {
			if deepEqual(v, o) {
				return true
			}
		}
		return false
	}
}

// constCheck is const.
func constCheck(value any) Check {
	if isPrimitive(value) {
		return func(v any) bool { return same(v, value) }
	}
	return func(v any) bool { return deepEqual(v, value) }
}

// anyCheck is anyOf.
func anyCheck(checks []Check) Check {
	return func(v any) bool {
		for _, c := range checks {
			if c(v) {
				return true
			}
		}
		return false
	}
}

// oneCheck is oneOf.
func oneCheck(checks []Check) Check {
	return func(v any) bool {
		n := 0
		for _, c := range checks {
			if c(v) {
				if n++; n > 1 {
					return false
				}
			}
		}
		return n == 1
	}
}

// notCheck is not.
func notCheck(check Check) Check {
	return func(v any) bool { return !check(v) }
}

// ifCheck is if, then and else.
func ifCheck(cond, then, otherwise Check) Check {
	return func(v any) bool {
		if cond(v) {
			return then(v)
		}
		return otherwise(v)
	}
}

// taggedCheck is a union of objects tagged by a const on key: the tag
// selects the one branch that can match.
func taggedCheck(key string, tags []any, checks []Check) Check {
	return func(v any) bool {
		o, ok := isObject(v)
		if !ok {
			return false
		}
		tag, ok := o[key]
		if !ok {
			return false
		}
		for i, t := range tags {
			if same(t, tag) {
				return checks[i](v)
			}
		}
		return false
	}
}

// deepEqual is JSON equality, as const, enum and uniqueItems compare: the
// same primitives, arrays with equal items in order, objects with the same
// keys and equal values (key order does not matter).
func deepEqual(a, b any) bool {
	if same(a, b) {
		return true
	}
	if x, ok := isArray(a); ok {
		y, ok := isArray(b)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !deepEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	x, ok := isObject(a)
	if !ok {
		return false
	}
	y, ok := isObject(b)
	if !ok || len(x) != len(y) {
		return false
	}
	for k, xv := range x {
		yv, ok := y[k]
		if !ok || !deepEqual(xv, yv) {
			return false
		}
	}
	return true
}

// Equal is JSON equality, as const, enum and uniqueItems compare.
func Equal(a, b any) bool { return deepEqual(a, b) }
