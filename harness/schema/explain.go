package schema

import (
	"math"
	"slices"
	"strings"
)

// Errors of a failed value: a walk over the schema that reports each failing
// keyword at the value it failed on. It runs only for values that failed the
// check, using the compiler's checks for subschemas.

type explained struct {
	path   string
	errors []ValidationError
}

// explainer explains failures of one compiled schema.
type explainer struct {
	c      *compiler
	schema any
	// memo are the errors of $ref targets for object values, within one
	// errors call: a recursive union explains each branch to pick the one to
	// blame, and every branch would explain the same children again,
	// exponentially in the depth.
	memo map[any]map[any]explained
}

func newExplainer(c *compiler, schema any) *explainer {
	c.root()
	return &explainer{c: c, schema: schema}
}

// errors are the errors of value, at least one (value failed the check).
func (e *explainer) errors(value any) []ValidationError {
	var out []ValidationError
	defer func() { e.memo = nil }()
	e.walk(e.schema, e.c.r.rootBase, value, "", &out)
	if len(out) == 0 {
		out = append(out, ValidationError{Path: "", Keyword: "schema", Message: "invalid"})
	}
	return out
}

func (e *explainer) ok(node any, base string, v any) bool {
	return e.c.check(node, base)(v)
}

func push(out *[]ValidationError, path, keyword, message string) {
	*out = append(*out, ValidationError{Path: path, Keyword: keyword, Message: message})
}

// walk: for $dynamicRef schemas this check runs outside the original
// dynamic scope, so their errors are approximate.
func (e *explainer) walk(n any, base string, v any, path string, out *[]ValidationError) {
	if b, ok := n.(bool); ok {
		if !b {
			push(out, path, "false", "no value is allowed here")
		}
		return
	}
	node, ok := isSchemaObject(n)
	if !ok {
		return
	}
	b := e.c.r.baseFor(node, base)
	if e.ok(node, b, v) {
		return
	}
	start := len(*out)
	at := func(keyword, message string) { push(out, path, keyword, message) }
	if ref, ok := node["$ref"].(string); e.c.draft == "7" && ok {
		e.walkRef(ref, b, v, path, out)
		return
	}
	if t, ok := node["type"]; ok {
		types, ok := isArray(t)
		if !ok {
			types = []any{t}
		}
		matched := false
		names := make([]string, len(types))
		for i, t := range types {
			s, _ := t.(string)
			names[i] = joinString(t)
			if check, ok := typeChecks[s]; ok && check(v) {
				matched = true
			}
		}
		if !matched {
			at("type", "expected "+strings.Join(names, " or ")+", got "+typeName(v))
			return
		}
	}
	if values, ok := isArray(node["enum"]); ok && !enumCheck(values)(v) {
		at("enum", "expected one of "+listValues(values))
	}
	if value, ok := node["const"]; ok && !constCheck(value)(v) {
		at("const", "expected "+stringify(value))
	}
	if s, ok := v.(string); ok {
		e.walkString(node, s, at)
	}
	if n, ok := toNumber(v); ok {
		e.walkNumber(node, n, at)
	}
	if o, ok := isObject(v); ok {
		e.walkObject(node, b, o, path, out)
	}
	if a, ok := isArray(v); ok {
		e.walkArray(node, b, a, path, out, at)
	}
	if all, ok := isArray(node["allOf"]); ok {
		for _, s := range all {
			e.walk(s, b, v, path, out)
		}
	}
	if branches, ok := isArray(node["anyOf"]); ok {
		e.walkUnion(branches, b, v, path, out, false)
	}
	if branches, ok := isArray(node["oneOf"]); ok {
		e.walkUnion(branches, b, v, path, out, true)
	}
	if not, ok := node["not"]; ok && e.ok(not, b, v) {
		at("not", "must not match the schema in not")
	}
	if cond, ok := node["if"]; ok {
		keyword := "else"
		if e.ok(cond, b, v) {
			keyword = "then"
		}
		if branch, ok := node[keyword]; ok {
			e.walk(branch, b, v, path, out)
		}
	}
	if ref, ok := node["$ref"].(string); ok {
		e.walkRef(ref, b, v, path, out)
	}
	if len(*out) == start && (hasOwn(node, "unevaluatedProperties") || hasOwn(node, "unevaluatedItems")) {
		e.walkUnevaluated(node, b, v, path, out)
	}
	if _, ok := node["$dynamicRef"].(string); len(*out) == start && ok {
		at("$dynamicRef", "does not match the dynamically referenced schema")
	}
}

func (e *explainer) walkRef(ref, base string, v any, path string, out *[]ValidationError) {
	target := e.c.r.resolve(ref, base)
	if target.node == false && e.c.r.isUnresolved(ref, base) {
		push(out, path, "$ref", "unresolved reference "+ref)
		return
	}
	node, isNode := isSchemaObject(target.node)
	if !isNode || isPrimitive(v) {
		e.walk(target.node, target.base, v, path, out)
		return
	}
	if e.memo == nil {
		e.memo = map[any]map[any]explained{}
	}
	values := e.memo[mapPointer(node)]
	if known, ok := values[valueKey(v)]; ok && known.path == path {
		*out = append(*out, known.errors...)
		return
	}
	var errors []ValidationError
	e.walk(node, target.base, v, path, &errors)
	if values == nil {
		values = map[any]explained{}
		e.memo[mapPointer(node)] = values
	}
	values[valueKey(v)] = explained{path, errors}
	*out = append(*out, errors...)
}

func (e *explainer) walkString(node SchemaObject, v string, at func(keyword, message string)) {
	n := float64(codePoints(v))
	if min, ok := toNumber(node["minLength"]); ok && n < min {
		at("minLength", "expected at least "+numberString(min)+" characters")
	}
	if max, ok := toNumber(node["maxLength"]); ok && n > max {
		at("maxLength", "expected at most "+numberString(max)+" characters")
	}
	if pattern, ok := node["pattern"].(string); ok && !sharedRegex(pattern).MatchString(v) {
		at("pattern", "expected to match "+pattern)
	}
	if name, ok := node["format"].(string); ok && e.c.formats != nil {
		if format, ok := e.c.formats[name]; ok && !format(v) {
			at("format", "expected format "+name)
		}
	}
}

func (e *explainer) walkNumber(node SchemaObject, v float64, at func(keyword, message string)) {
	if b, ok := toNumber(node["minimum"]); ok && v < b {
		at("minimum", "expected >= "+numberString(b))
	}
	if b, ok := toNumber(node["maximum"]); ok && v > b {
		at("maximum", "expected <= "+numberString(b))
	}
	if b, ok := toNumber(node["exclusiveMinimum"]); ok && v <= b {
		at("exclusiveMinimum", "expected > "+numberString(b))
	}
	if b, ok := toNumber(node["exclusiveMaximum"]); ok && v >= b {
		at("exclusiveMaximum", "expected < "+numberString(b))
	}
	if b, ok := toNumber(node["multipleOf"]); ok && !isMultiple(v, b) {
		at("multipleOf", "expected a multiple of "+numberString(b))
	}
}

func (e *explainer) walkObject(node SchemaObject, b string, v map[string]any, path string, out *[]ValidationError) {
	at := func(keyword, message, path string) { push(out, path, keyword, message) }
	properties, _ := isSchemaObject(node["properties"])
	required, _ := isArray(node["required"])
	for _, r := range required {
		k, ok := r.(string)
		if !ok {
			continue
		}
		if !hasOwn(v, k) {
			at("required", "missing", pointer(path, k))
		}
	}
	for _, k := range sortedKeys(properties) {
		if x, ok := v[k]; ok {
			e.walk(properties[k], b, x, pointer(path, k), out)
		}
	}
	patterns := entries(node["patternProperties"])
	additional, hasAdditional := node["additionalProperties"]
	names, hasNames := node["propertyNames"]
	for _, k := range sortedKeys(v) {
		matched := hasOwn(properties, k)
		for _, p := range patterns {
			if sharedRegex(p.key).MatchString(k) {
				matched = true
				e.walk(p.value, b, v[k], pointer(path, k), out)
			}
		}
		if !matched && hasAdditional {
			if additional == false {
				at("additionalProperties", "unknown field", pointer(path, k))
			} else {
				e.walk(additional, b, v[k], pointer(path, k), out)
			}
		}
		if hasNames && !e.ok(names, b, k) {
			at("propertyNames", "invalid property name", pointer(path, k))
		}
	}
	count := float64(len(v))
	if min, ok := toNumber(node["minProperties"]); ok && count < min {
		at("minProperties", "expected at least "+numberString(min)+" properties", path)
	}
	if max, ok := toNumber(node["maxProperties"]); ok && count > max {
		at("maxProperties", "expected at most "+numberString(max)+" properties", path)
	}
	dependencies := map[string]any{}
	if dr, ok := isSchemaObject(node["dependentRequired"]); ok && e.c.draft != "7" {
		for k, d := range dr {
			dependencies[k] = d
		}
	}
	if ds, ok := isSchemaObject(node["dependencies"]); ok {
		for k, d := range ds {
			dependencies[k] = d
		}
	}
	for _, k := range sortedKeys(dependencies) {
		if !hasOwn(v, k) {
			continue
		}
		list, ok := isArray(dependencies[k])
		if !ok {
			e.walk(dependencies[k], b, v, path, out)
			continue
		}
		for _, r := range list {
			if name := valueString(r); !hasOwn(v, name) {
				at("dependentRequired", "required when "+k+" is present", pointer(path, name))
			}
		}
	}
	if e.c.draft != "7" {
		for _, d := range entries(node["dependentSchemas"]) {
			if hasOwn(v, d.key) {
				e.walk(d.value, b, v, path, out)
			}
		}
	}
}

func (e *explainer) walkArray(node SchemaObject, b string, v []any, path string, out *[]ValidationError, at func(keyword, message string)) {
	var prefix []any
	var rest any
	hasRest := false
	if items, ok := isArray(node["items"]); ok {
		prefix = items
		rest, hasRest = node["additionalItems"]
	} else {
		if items, ok := isArray(node["prefixItems"]); ok && e.c.draft != "7" {
			prefix = items
		}
		rest, hasRest = node["items"]
	}
	for i, x := range v {
		if i < len(prefix) {
			e.walk(prefix[i], b, x, pointer(path, numberString(float64(i))), out)
		} else if hasRest {
			e.walk(rest, b, x, pointer(path, numberString(float64(i))), out)
		}
	}
	n := float64(len(v))
	if min, ok := toNumber(node["minItems"]); ok && n < min {
		at("minItems", "expected at least "+numberString(min)+" items")
	}
	if max, ok := toNumber(node["maxItems"]); ok && n > max {
		at("maxItems", "expected at most "+numberString(max)+" items")
	}
	if node["uniqueItems"] == true && !uniqueCheck(v) {
		at("uniqueItems", "expected unique items")
	}
	if contains, ok := node["contains"]; ok {
		min, max := 1.0, math.Inf(1)
		if e.c.draft != "7" {
			if n, ok := toNumber(node["minContains"]); ok {
				min = n
			}
			if n, ok := toNumber(node["maxContains"]); ok {
				max = n
			}
		}
		if !containsCheck(e.c.check(contains, b), min, max)(v) {
			at("contains", containsMessage(min, max))
		}
	}
}

type unionTag struct {
	key    string
	values []any
}

func (e *explainer) walkUnion(branches []any, b string, v any, path string, out *[]ValidationError, exactlyOne bool) {
	matches := 0
	for _, s := range branches {
		if e.ok(s, b, v) {
			matches++
		}
	}
	if matches == 1 || (!exactlyOne && matches > 0) {
		return
	}
	keyword := "anyOf"
	if exactlyOne {
		keyword = "oneOf"
	}
	if matches > 1 {
		push(out, path, keyword, "matches more than one alternative")
		return
	}
	// A tagged union reports the branch its tag selects; otherwise the branch
	// whose first error is deepest.
	if o, ok := isObject(v); ok {
		if tag, ok := e.tagOf(branches, b); ok {
			i := -1
			if x, ok := o[tag.key]; ok {
				i = slices.IndexFunc(tag.values, func(t any) bool { return same(t, x) })
			}
			if i < 0 {
				push(out, pointer(path, tag.key), keyword, "expected one of "+listValues(tag.values))
			} else {
				e.walk(branches[i], b, v, path, out)
			}
			return
		}
	}
	// An object is blamed on the branch that declares most of its properties
	// (the one it was most likely meant for), then on the branch whose first
	// error is deepest.
	var best []ValidationError
	bestDeclared := 0
	for _, s := range branches {
		var errors []ValidationError
		e.walk(s, b, v, path, &errors)
		if len(errors) == 0 {
			continue
		}
		declared := 0
		if o, ok := isObject(v); ok {
			declared = e.declaredKeys(s, b, o)
		}
		if best == nil || declared > bestDeclared || (declared == bestDeclared && len(errors[0].Path) > len(best[0].Path)) {
			best, bestDeclared = errors, declared
		}
	}
	if best == nil {
		best = []ValidationError{{Path: path, Keyword: keyword, Message: "matches no alternative"}}
	}
	*out = append(*out, best...)
}

// resolveBranch is a branch through its $ref.
func (e *explainer) resolveBranch(s any, b string) any {
	if branch, ok := isSchemaObject(s); ok {
		if ref, ok := branch["$ref"].(string); ok {
			return e.c.r.resolve(ref, e.c.r.baseFor(branch, b)).node
		}
	}
	return s
}

// declaredKeys is how many of the keys of v the branch s (through a $ref)
// declares in properties.
func (e *explainer) declaredKeys(s any, b string, v map[string]any) int {
	node, _ := isSchemaObject(e.resolveBranch(s, b))
	properties, _ := isSchemaObject(node["properties"])
	n := 0
	for k := range v {
		if hasOwn(properties, k) {
			n++
		}
	}
	return n
}

func (e *explainer) tagOf(branches []any, b string) (unionTag, bool) {
	if len(branches) == 0 {
		return unionTag{}, false
	}
	resolvedNodes := make([]any, len(branches))
	for i, s := range branches {
		resolvedNodes[i] = e.resolveBranch(s, b)
	}
	first, ok := isSchemaObject(resolvedNodes[0])
	if !ok {
		return unionTag{}, false
	}
	firstProperties, ok := isSchemaObject(first["properties"])
	if !ok {
		return unionTag{}, false
	}
	for _, key := range sortedKeys(firstProperties) {
		values := make([]any, len(resolvedNodes))
		distinct := map[any]bool{}
		primitive := true
		for i, s := range resolvedNodes {
			node, _ := isSchemaObject(s)
			properties, _ := isSchemaObject(node["properties"])
			tag, _ := isSchemaObject(properties[key])
			value, ok := tag["const"]
			if !ok || !isPrimitive(value) {
				primitive = false
				break
			}
			values[i] = value
			distinct[valueKey(value)] = true
		}
		if primitive && len(distinct) == len(values) {
			return unionTag{key, values}, true
		}
	}
	return unionTag{}, false
}

func (e *explainer) walkUnevaluated(node SchemaObject, b string, v any, path string, out *[]ValidationError) {
	// b already applies the node's $id; the copy must not apply it again.
	rest := SchemaObject{}
	for k, x := range node {
		if k != "unevaluatedProperties" && k != "unevaluatedItems" && k != "$id" {
			rest[k] = x
		}
	}
	a := newAnnotations()
	e.c.annotating(rest, b)(v, a)
	if o, ok := isObject(v); ok && !a.allProps {
		if s, ok := node["unevaluatedProperties"]; ok {
			for _, k := range sortedKeys(o) {
				if a.props[k] {
					continue
				}
				if s == false {
					push(out, pointer(path, k), "unevaluatedProperties", "unknown field")
				} else {
					e.walk(s, b, o[k], pointer(path, k), out)
				}
			}
		}
	}
	if list, ok := isArray(v); ok && !a.allItems {
		if s, ok := node["unevaluatedItems"]; ok {
			for i := a.items; i < len(list); i++ {
				if a.indexes[i] {
					continue
				}
				p := pointer(path, numberString(float64(i)))
				if s == false {
					push(out, p, "unevaluatedItems", "unexpected item")
				} else {
					e.walk(s, b, list[i], p, out)
				}
			}
		}
	}
}

// listedValues: enum errors name the allowed values; a long list (an enum
// of thousands) is cut, so the message stays readable.
const listedValues = 20

// listValues is values as JSON, at most listedValues of them, then how many
// more there are.
func listValues(values []any) string {
	if len(values) <= listedValues {
		return stringify(values)
	}
	listed := stringify(values[:listedValues])
	return listed[:len(listed)-1] + ", ... and " + numberString(float64(len(values)-listedValues)) + " more]"
}

func containsMessage(min, max float64) string {
	plural := func(n float64) string {
		if n == 1 {
			return "item"
		}
		return "items"
	}
	if math.IsInf(max, 1) {
		return "expected at least " + numberString(min) + " matching " + plural(min)
	}
	if min == 0 {
		return "expected at most " + numberString(max) + " matching " + plural(max)
	}
	return "expected between " + numberString(min) + " and " + numberString(max) + " matching items"
}

func pointer(path, key string) string {
	return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

// joinString is a type name as Array#join writes it.
func joinString(t any) string {
	if t == nil {
		return ""
	}
	return valueString(t)
}

func typeName(v any) string {
	if n, ok := toNumber(v); ok {
		if isInteger(n) {
			return "integer"
		}
		if !isFinite(n) {
			return numberString(n)
		}
		return "number"
	}
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	}
	if _, ok := isArray(v); ok {
		return "array"
	}
	return "object"
}
