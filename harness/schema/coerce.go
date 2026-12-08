package schema

import (
	"maps"
	"math"
	"math/big"
	"regexp"
	"strings"
	"unsafe"
)

// Coercion: turns a loosely typed value (a model's tool call arguments, form
// input, query strings) into the value a schema most likely meant, before it
// is checked. Only validators compiled with Coerce have it, and they build
// it on their first Coerce or Parse; the check path never runs it.
//
// Three passes, in this order:
//  1. Optional nulls: a null in an optional property whose schema rejects
//     null is dropped, as if omitted.
//  2. Conversion rules after TypeBox's Value.Convert, keyed on JSON Schema
//     structure ($ref, const, enum, anyOf/oneOf, allOf, type,
//     items/prefixItems, properties/patternProperties): null becomes "null"
//     for a string, "3.5" becomes 3 for an integer, a single value becomes a
//     one-item array, and a union takes the first branch whose conversion
//     passes.
//  3. Primitive coercion by type (also type arrays), as in Ajv's
//     coerceTypes: what pass 2 left, for example a type array
//     ["integer", "null"], or "" for null.
//
// A value that cannot be coerced is left as it is; the check then reports
// it. Every pass is copy-on-write: an object or array is copied only when
// one of its members changes, so an unchanged value comes back as itself and
// the input is never modified.

type enteredPair struct {
	node  unsafe.Pointer
	value any
}

// coercer coerces values for one compiled schema.
type coercer struct {
	c      *compiler
	schema any
	// entered are the (schema node, value) pairs pass 2 is converting through
	// a re-entry point, as a stack. Conversion can enter a node again with
	// the same value only through a $ref or by wrapping a single value into
	// an array: a recursive schema that meets a value no branch accepts would
	// convert it without end. A pair already on the stack leaves the value
	// unchanged.
	entered []enteredPair
	// cuts counts the re-entries cut short in this coerce call; results
	// computed across one are not memoized.
	cuts int
	// memo are the results of $ref targets by (node, value) within one
	// coerce call: a recursive union whose branches all convert the same
	// children (and all fail) would convert them once per branch,
	// exponentially in the depth.
	memo map[unsafe.Pointer]map[any]any
}

func newCoercer(c *compiler, schema any) *coercer {
	return &coercer{c: c, schema: schema}
}

// coerce is value coerced: a copy along the changed paths only, or value
// itself when nothing changes.
func (k *coercer) coerce(value any) any {
	base := k.c.r.rootBase
	withoutNulls := k.dropOptionalNulls(value, k.schema, base)
	return k.coerceTypes(k.convertOnly(withoutNulls), k.schema, base)
}

// convertOnly is pass 2 alone.
func (k *coercer) convertOnly(value any) any {
	defer func() {
		k.memo = nil
		k.cuts = 0
	}()
	return k.convert(k.schema, k.c.r.rootBase, value)
}

// reenter is node converted for value at a re-entry point: unchanged when
// that pair is already being converted.
func (k *coercer) reenter(node SchemaObject, base string, value any, memoize bool) any {
	p := mapPointer(node)
	for _, e := range k.entered {
		if e.node == p && objectIs(e.value, value) {
			k.cuts++
			return value
		}
	}
	if memoize {
		if result, ok := k.memo[p][valueKey(value)]; ok {
			return result
		}
	}
	cuts := k.cuts
	k.entered = append(k.entered, enteredPair{p, value})
	result := func() any {
		defer func() { k.entered = k.entered[:len(k.entered)-1] }()
		return k.convert(node, base, value)
	}()
	if memoize && k.cuts == cuts {
		if k.memo == nil {
			k.memo = map[unsafe.Pointer]map[any]any{}
		}
		values := k.memo[p]
		if values == nil {
			values = map[any]any{}
			k.memo[p] = values
		}
		values[valueKey(value)] = result
	}
	return result
}

// passes reports whether value passes the schema node; ok is false when
// node cannot be compiled.
func (k *coercer) passes(node any, base string, value any) (passed, ok bool) {
	passed, err := catch(func() bool { return k.c.check(node, k.baseOf(node, base))(value) })
	return passed, err == nil
}

func (k *coercer) passesTrue(node any, base string, value any) bool {
	passed, ok := k.passes(node, base, value)
	return ok && passed
}

func (k *coercer) baseOf(node any, base string) string {
	if s, ok := isSchemaObject(node); ok {
		return k.c.r.baseFor(s, base)
	}
	return base
}

type patternSchema struct {
	re     *regexp.Regexp
	schema any
}

func patternSchemas(value any) []patternSchema {
	var out []patternSchema
	for _, e := range entries(value) {
		out = append(out, patternSchema{sharedRegex(e.key), e.value})
	}
	return out
}

// objectWriter copies value on its first change.
type objectWriter struct {
	value map[string]any
	out   map[string]any
}

func (w *objectWriter) current() map[string]any {
	if w.out != nil {
		return w.out
	}
	return w.value
}

func (w *objectWriter) set(key string, next any) {
	if same(next, w.current()[key]) {
		return
	}
	if w.out == nil {
		w.out = maps.Clone(w.value)
	}
	w.out[key] = next
}

func (w *objectWriter) delete(key string) {
	if w.out == nil {
		w.out = maps.Clone(w.value)
	}
	delete(w.out, key)
}

func (w *objectWriter) result() any {
	return w.current()
}

// Pass 1: optional nulls

func (k *coercer) dropOptionalNulls(value, schema any, base string) any {
	s, ok := isSchemaObject(schema)
	if !ok {
		return value
	}
	b := k.baseOf(s, base)
	if a, ok := isArray(value); ok {
		return mapItems(a, func(item any, i int) any {
			itemSchema, ok := itemSchemaAt(s, i)
			if !ok {
				return item
			}
			return k.dropOptionalNulls(item, itemSchema, b)
		})
	}
	o, ok := isObject(value)
	if !ok {
		return value
	}
	properties, hasProperties := isSchemaObject(s["properties"])
	patterns := patternSchemas(s["patternProperties"])
	additional, hasAdditional := isSchemaObject(s["additionalProperties"])
	if len(patterns) == 0 && !hasAdditional && !hasProperties {
		return value
	}
	required := map[any]bool{}
	if list, ok := isArray(s["required"]); ok {
		for _, r := range list {
			required[valueKey(r)] = true
		}
	}
	w := &objectWriter{value: o}
	for _, key := range sortedKeys(properties) {
		x, ok := o[key]
		if !ok {
			continue
		}
		property := properties[key]
		p, isObj := isSchemaObject(property)
		_, isRef := p["$ref"].(string)
		isRef = isObj && isRef
		if x == nil && !required[key] && !isRef {
			if passed, ok := k.passes(property, b, nil); ok && !passed {
				w.delete(key)
				continue
			}
		}
		w.set(key, k.dropOptionalNulls(x, property, b))
	}
	// Values of pattern and additional properties are walked for their own
	// optional nulls; the keys themselves are not optional properties, so
	// they stay.
	if len(patterns) > 0 || hasAdditional {
		for _, key := range sortedKeys(o) {
			matched := hasOwn(properties, key)
			for _, p := range patterns {
				if !p.re.MatchString(key) {
					continue
				}
				matched = true
				w.set(key, k.dropOptionalNulls(w.current()[key], p.schema, b))
			}
			if !matched && hasAdditional {
				w.set(key, k.dropOptionalNulls(o[key], additional, b))
			}
		}
	}
	return w.result()
}

// Pass 2: TypeBox's conversion rules

func (k *coercer) convert(node any, base string, value any) any {
	s, ok := isSchemaObject(node)
	if !ok {
		return value
	}
	b := k.baseOf(s, base)
	if ref, ok := s["$ref"].(string); ok {
		target, err := catch(func() resolved { return k.c.r.resolve(ref, b) })
		if err != nil {
			return value
		}
		if t, ok := isSchemaObject(target.node); ok {
			return k.reenter(t, target.base, value, true)
		}
		return value
	}
	return k.convertNode(s, b, value)
}

// convertNode is one schema node's conversion: its first keyword among
// const, enum, the unions, allOf and type.
func (k *coercer) convertNode(node SchemaObject, b string, value any) any {
	if literal, ok := node["const"]; ok {
		return convertLiteral(literal, value)
	}
	if values, ok := isArray(node["enum"]); ok {
		return k.convertEnum(node, values, b, value)
	}
	// A union or intersection node may also declare members (plain JSON
	// Schema; TypeBox's never do): they convert after the branches.
	if branches, ok := isArray(node["anyOf"]); ok {
		return k.convertUnion(node, branches, b, value)
	}
	if branches, ok := isArray(node["oneOf"]); ok {
		return k.convertUnion(node, branches, b, value)
	}
	if all, ok := isArray(node["allOf"]); ok {
		next := value
		for _, member := range all {
			next = k.convert(member, b, next)
		}
		return k.convertMembers(node, b, next)
	}
	t, ok := node["type"]
	if !ok {
		if hasOwn(node, "properties") || hasOwn(node, "patternProperties") {
			return k.convertObject(node, b, value)
		}
		if hasOwn(node, "items") || hasOwn(node, "prefixItems") {
			return k.convertArray(node, b, value)
		}
		return value
	}
	switch t {
	case "string":
		if s, ok := tryString(value); ok {
			return s
		}
	case "number":
		if n, ok := tryNumber(value); ok {
			return n
		}
	case "integer":
		if n, ok := tryNumber(value); ok {
			return math.Trunc(n)
		}
	case "boolean":
		if v, ok := tryBoolean(value); ok {
			return v
		}
	case "null":
		if tryNull(value) {
			return nil
		}
	case "array":
		return k.convertArray(node, b, value)
	case "object":
		return k.convertObject(node, b, value)
	}
	return value
}

// convertEnum: an enum is a union of its values: a member stays, else the
// first value the input converts to.
func (k *coercer) convertEnum(node SchemaObject, values []any, base string, value any) any {
	for _, member := range values {
		if same(member, value) {
			return value
		}
	}
	for _, member := range values {
		candidate := convertLiteral(member, value)
		if !same(candidate, value) && k.passesTrue(node, base, candidate) {
			return candidate
		}
	}
	return value
}

// convertUnion: a value one branch accepts stays; else the first branch's
// conversion that the whole union accepts. Branches are converted in order
// and only until one is accepted, so a later recursive branch is not entered
// needlessly. A node that also declares members converts them into each
// candidate before it is checked, so a branch is not discarded for a
// sibling property that is converted after it.
func (k *coercer) convertUnion(node SchemaObject, branches []any, base string, value any) any {
	for _, branch := range branches {
		if k.passesTrue(branch, base, value) {
			return k.convertMembers(node, base, value)
		}
	}
	for _, branch := range branches {
		candidate := k.convertMembers(node, base, k.convert(branch, base, value))
		if k.passesTrue(node, base, candidate) {
			return candidate
		}
	}
	return k.convertMembers(node, base, value)
}

// convertMembers converts the object members of a union or intersection
// node, when it declares any.
func (k *coercer) convertMembers(node SchemaObject, base string, value any) any {
	if hasOwn(node, "properties") || hasOwn(node, "patternProperties") || hasOwn(node, "additionalProperties") {
		return k.convertObject(node, base, value)
	}
	return value
}

func (k *coercer) convertArray(node SchemaObject, base string, value any) any {
	prefix, isTuple := isArray(node["items"])
	itemsArray := isTuple
	if !isTuple {
		prefix, isTuple = isArray(node["prefixItems"])
	}
	if isTuple {
		// A tuple converts its items and never wraps a single value.
		a, ok := isArray(value)
		if !ok {
			return value
		}
		rest, hasRest := node["items"]
		if itemsArray {
			hasRest = false
		}
		return mapItems(a, func(item any, i int) any {
			if i < len(prefix) {
				return k.convert(prefix[i], base, item)
			}
			if hasRest {
				return k.convert(rest, base, item)
			}
			return item
		})
	}
	items, hasItems := node["items"]
	if a, ok := isArray(value); ok {
		if !hasItems {
			return value
		}
		return mapItems(a, func(item any, _ int) any { return k.convert(items, base, item) })
	}
	// The wrapped single value is converted by the item schema with the same
	// value: a re-entry point.
	if item, ok := isSchemaObject(items); ok {
		return []any{k.reenter(item, base, value, false)}
	}
	return []any{value}
}

func (k *coercer) convertObject(node SchemaObject, base string, value any) any {
	o, ok := isObject(value)
	if !ok {
		return value
	}
	properties, _ := isSchemaObject(node["properties"])
	patterns := patternSchemas(node["patternProperties"])
	additional, hasAdditional := isSchemaObject(node["additionalProperties"])
	w := &objectWriter{value: o}
	for _, key := range sortedKeys(o) {
		next := o[key]
		matched := hasOwn(properties, key)
		if matched {
			next = k.convert(properties[key], base, next)
		}
		for _, p := range patterns {
			if !p.re.MatchString(key) {
				continue
			}
			matched = true
			next = k.convert(p.schema, base, next)
		}
		if !matched && hasAdditional {
			next = k.convert(additional, base, next)
		}
		if !same(next, o[key]) {
			if w.out == nil {
				w.out = maps.Clone(o)
			}
			w.out[key] = next
		}
	}
	return w.result()
}

// Pass 3: primitive coercion by type

func (k *coercer) coerceTypes(value, schema any, base string) any {
	s, ok := isSchemaObject(schema)
	if !ok {
		return value
	}
	b := k.baseOf(s, base)
	next := value
	if all, ok := isArray(s["allOf"]); ok {
		for _, member := range all {
			next = k.coerceTypes(next, member, b)
		}
	}
	if branches, ok := isArray(s["anyOf"]); ok {
		next = k.coerceUnion(next, branches, b)
	}
	if branches, ok := isArray(s["oneOf"]); ok {
		next = k.coerceUnion(next, branches, b)
	}
	types := typesOf(s)
	matchesUnionMember := false
	if len(types) > 1 {
		for _, t := range types {
			if matchesType(next, t) {
				matchesUnionMember = true
			}
		}
	}
	if len(types) > 0 && !matchesUnionMember {
		for _, t := range types {
			if candidate := coercePrimitive(next, t); !same(candidate, next) {
				next = candidate
				break
			}
		}
	}
	for _, t := range types {
		if t == "object" {
			if o, ok := isObject(next); ok {
				next = k.coerceProperties(o, s, b)
			}
			break
		}
	}
	for _, t := range types {
		if t == "array" {
			if a, ok := isArray(next); ok {
				next = k.coerceItems(a, s, b)
			}
			break
		}
	}
	return next
}

func (k *coercer) coerceUnion(value any, branches []any, base string) any {
	for _, branch := range branches {
		if k.passesTrue(branch, base, value) {
			return value
		}
	}
	for _, branch := range branches {
		coerced := k.coerceTypes(value, branch, base)
		if k.passesTrue(branch, base, coerced) {
			return coerced
		}
	}
	return value
}

func (k *coercer) coerceProperties(value map[string]any, schema SchemaObject, base string) any {
	properties, _ := isSchemaObject(schema["properties"])
	patterns := patternSchemas(schema["patternProperties"])
	additional, hasAdditional := isSchemaObject(schema["additionalProperties"])
	w := &objectWriter{value: value}
	for _, key := range sortedKeys(properties) {
		if x, ok := value[key]; ok {
			w.set(key, k.coerceTypes(x, properties[key], base))
		}
	}
	for _, key := range sortedKeys(value) {
		matched := hasOwn(properties, key)
		for _, p := range patterns {
			if !p.re.MatchString(key) {
				continue
			}
			matched = true
			w.set(key, k.coerceTypes(w.current()[key], p.schema, base))
		}
		if !matched && hasAdditional {
			w.set(key, k.coerceTypes(value[key], additional, base))
		}
	}
	return w.result()
}

func (k *coercer) coerceItems(value []any, schema SchemaObject, base string) any {
	return mapItems(value, func(item any, i int) any {
		itemSchema, _ := itemSchemaAt(schema, i)
		if _, ok := isSchemaObject(itemSchema); ok {
			return k.coerceTypes(item, itemSchema, base)
		}
		return item
	})
}

// itemSchemaAt is the schema of an array's item at index: a tuple's
// (prefixItems, or a draft-7 items array) for its prefix, items after
// prefixItems, or items for every item; false when nothing applies.
func itemSchemaAt(schema SchemaObject, index int) (any, bool) {
	if items, ok := isArray(schema["items"]); ok {
		if index < len(items) {
			return items[index], true
		}
		return nil, false
	}
	if prefix, ok := isArray(schema["prefixItems"]); ok && index < len(prefix) {
		return prefix[index], true
	}
	items, ok := schema["items"]
	return items, ok
}

// mapItems is items mapped by f; items itself when every item maps to
// itself.
func mapItems(items []any, f func(item any, index int) any) any {
	var out []any
	for i, item := range items {
		next := f(item, i)
		if same(next, item) {
			continue
		}
		if out == nil {
			out = make([]any, len(items))
			copy(out, items)
		}
		out[i] = next
	}
	if out == nil {
		return items
	}
	return out
}

// TypeBox's conversions of one value: a result, or false when there is
// none.

// convertLiteral is a literal (const, an enum value) taken from a value of
// another type that converts to exactly it.
func convertLiteral(literal, value any) any {
	if same(literal, value) {
		return value
	}
	var result any
	ok := false
	if _, isNumber := toNumber(literal); isNumber {
		result, ok = tryNumber(value)
	} else {
		switch literal.(type) {
		case string:
			result, ok = tryString(value)
		case bool:
			result, ok = tryBoolean(value)
		}
	}
	if ok && same(result, literal) {
		return result
	}
	return value
}

func finiteNumber(value any) (float64, bool) {
	n, ok := toNumber(value)
	return n, ok && isFinite(n)
}

func tryString(value any) (string, bool) {
	if b, ok := value.(bool); ok {
		return valueString(b), true
	}
	if n, ok := finiteNumber(value); ok {
		return numberString(n), true
	}
	switch v := value.(type) {
	case nil:
		return "null", true
	case string:
		return v, true
	}
	return "", false
}

const maxSafeInteger = 1<<53 - 1

var (
	maxBigInt = big.NewInt(maxSafeInteger)
	minBigInt = big.NewInt(-maxSafeInteger)
)

func tryNumber(value any) (float64, bool) {
	if b, ok := value.(bool); ok {
		if b {
			return 1, true
		}
		return 0, true
	}
	if n, ok := finiteNumber(value); ok {
		return n, true
	}
	if value == nil {
		return 0, true
	}
	s, ok := value.(string)
	if !ok {
		return 0, false
	}
	if coerced := stringToNumber(s); isFinite(coerced) {
		return coerced, true
	}
	switch strings.ToLower(s) {
	case "false":
		return 0, true
	case "true":
		return 1, true
	}
	if big, ok := bigIntOfString(s); ok && big.Cmp(maxBigInt) <= 0 && big.Cmp(minBigInt) >= 0 {
		return float64(big.Int64()), true
	}
	return 0, false
}

var (
	bigIntSuffixed = regexp.MustCompile(`^-?(0|[1-9]\d*)n$`)
	bigIntDecimal  = regexp.MustCompile(`^-?(0|[1-9]\d*)\.\d+$`)
	bigIntPlain    = regexp.MustCompile(`^-?(0|[1-9]\d*)$`)
)

// bigIntOfString is TypeBox's TryBigInt of a string: 12n, 12.5 (truncated)
// or 12.
func bigIntOfString(value string) (*big.Int, bool) {
	switch {
	case bigIntSuffixed.MatchString(value):
		value = value[:len(value)-1]
	case bigIntDecimal.MatchString(value):
		value, _, _ = strings.Cut(value, ".")
	case !bigIntPlain.MatchString(value):
		return nil, false
	}
	return new(big.Int).SetString(value, 10)
}

func tryBoolean(value any) (bool, bool) {
	if b, ok := value.(bool); ok {
		return b, true
	}
	if n, ok := finiteNumber(value); ok {
		switch n {
		case 0:
			return false, true
		case 1:
			return true, true
		}
		return false, false
	}
	if value == nil {
		return false, true
	}
	s, ok := value.(string)
	if !ok {
		return false, false
	}
	lowercase := strings.ToLower(s)
	if lowercase == "false" || s == "0" {
		return false, true
	}
	if lowercase == "true" || s == "1" {
		return true, true
	}
	return false, false
}

func tryNull(value any) bool {
	if b, ok := value.(bool); ok {
		return !b
	}
	if n, ok := finiteNumber(value); ok {
		return n == 0
	}
	if value == nil {
		return true
	}
	s, ok := value.(string)
	if !ok {
		return false
	}
	lowercase := strings.ToLower(s)
	return lowercase == "undefined" || lowercase == "null" || s == "" || s == "0"
}

func typesOf(schema SchemaObject) []string {
	if t, ok := schema["type"].(string); ok {
		return []string{t}
	}
	var types []string
	if list, ok := isArray(schema["type"]); ok {
		for _, t := range list {
			if s, ok := t.(string); ok {
				types = append(types, s)
			}
		}
	}
	return types
}

func matchesType(value any, t string) bool {
	switch t {
	case "number":
		return isNumber(value)
	case "integer":
		return isInt(value)
	case "boolean":
		return isBoolean(value)
	case "string":
		return isString(value)
	case "null":
		return value == nil
	case "array":
		return isArrayC(value)
	case "object":
		return isObjectC(value)
	}
	return false
}

func coercePrimitive(value any, t string) any {
	switch t {
	case "number", "integer":
		if value == nil {
			return 0.0
		}
		if s, ok := value.(string); ok && jsTrim(s) != "" {
			parsed := stringToNumber(s)
			if (t == "number" && isFinite(parsed)) || (t == "integer" && isInteger(parsed)) {
				return parsed
			}
		}
		if b, ok := value.(bool); ok {
			if b {
				return 1.0
			}
			return 0.0
		}
		return value
	case "boolean":
		if value == nil {
			return false
		}
		if value == "true" || same(value, 1) {
			return true
		}
		if value == "false" || same(value, 0) {
			return false
		}
		return value
	case "string":
		if value == nil {
			return ""
		}
		if _, ok := toNumber(value); ok {
			return valueString(value)
		}
		if b, ok := value.(bool); ok {
			return valueString(b)
		}
		return value
	case "null":
		if value == "" || same(value, 0) || value == false {
			return nil
		}
		return value
	}
	return value
}
