package schema

import (
	"fmt"
	"math"
	"regexp"
	"slices"
)

// The compiler: a schema to one check closure, built once. Keywords group by
// the type they constrain, so a value is classified once per schema, and the
// common shapes (closed objects, arrays of one item schema, tagged unions)
// get one specialized closure each.

// compileError is what a compile throws: a malformed schema, a $ref that
// names nothing, a pattern that does not compile.
type compileError struct{ message string }

func (e compileError) Error() string { return e.message }

func throw(format string, args ...any) {
	panic(compileError{fmt.Sprintf(format, args...)})
}

// catch runs f and returns what it throws: a compileError, or restart.
func catch[T any](f func() T) (v T, err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(error)
			if _, known := r.(compileError); !known {
				if _, known = r.(restart); !known || !ok {
					panic(r)
				}
			}
			err = e
		}
	}()
	return f(), nil
}

// restart is thrown when a compile without dynamic scope tracking meets a
// bookended $dynamicRef: compile again with it.
type restart struct{}

func (restart) Error() string { return "restart" }

// compiler is one compile of a schema. Its caches and indexes are garbage
// once the root check is built.
type compiler struct {
	r       *resolver
	draft   string
	formats map[string]FormatCheck
	// dynamic: whether checks track the dynamic scope (the schema has a
	// bookended $dynamicRef).
	dynamic         bool
	schema          JsonSchema
	scope           *dynamicScope
	cache           map[any]Check
	annotatingCache map[any]annotatingCheck
}

func newCompiler(schema JsonSchema, options CompileOptions, dynamic bool) *compiler {
	r := newResolver(schema, options)
	return &compiler{
		r:               r,
		draft:           r.draft,
		formats:         options.Formats,
		dynamic:         dynamic,
		schema:          schema,
		scope:           &dynamicScope{},
		cache:           map[any]Check{},
		annotatingCache: map[any]annotatingCheck{},
	}
}

// root is the check of the root schema.
func (c *compiler) root() Check {
	return c.check(c.schema, c.r.rootBase)
}

// check is the check of a schema (cached by schema object; a recursive
// reference goes through an indirection).
func (c *compiler) check(n any, base string) Check {
	if b, ok := n.(bool); ok {
		if b {
			return always
		}
		return never
	}
	node, ok := isSchemaObject(n)
	if !ok {
		throw("A schema must be an object or a boolean, got %s", stringify(n))
	}
	key := mapPointer(node)
	if cached, ok := c.cache[key]; ok {
		return cached
	}
	if bare := c.bareType(node); bare != nil {
		return bare
	}
	slot := &checkSlot{}
	c.cache[key] = indirect(slot)
	check := c.build(node, c.r.baseFor(node, base))
	slot.check = check
	c.cache[key] = check
	return check
}

func (c *compiler) build(node SchemaObject, base string) Check {
	if ref, ok := node["$ref"].(string); c.draft == "7" && ok {
		return c.ref(ref, base)
	}
	if c.draft != "7" && (hasOwn(node, "unevaluatedProperties") || hasOwn(node, "unevaluatedItems")) {
		return withFreshAnnotations(c.annotating(node, base))
	}
	check := c.plain(node, base)
	if c.dynamic && c.r.isResource(node, base) {
		return scopedCheck(c.scope, base, check)
	}
	return check
}

// bareType is the shared check of a schema that is only a type (with
// annotations), always for one with no assertion at all; nil for every
// other schema.
func (c *compiler) bareType(node SchemaObject) Check {
	var typ any
	hasType := false
	for k, v := range node {
		if k == "type" {
			typ, hasType = v, true
		} else if !neutralKeywords[k] {
			return nil
		}
	}
	if !hasType {
		return always
	}
	if s, ok := typ.(string); ok {
		return typeChecks[s]
	}
	return nil
}

// plain is every keyword of node, not tracking annotations.
func (c *compiler) plain(node SchemaObject, base string) Check {
	var parts []Check
	var types []any
	if t, ok := node["type"]; ok {
		if list, ok := isArray(t); ok {
			types = list
		} else {
			types = []any{t}
		}
	}
	var single any
	if len(types) == 1 {
		single = types[0]
	}
	str := c.stringGroup(node, single == "string")
	if str != nil {
		parts = append(parts, str)
	}
	numeric := single == "number" || single == "integer"
	mode := 0
	switch single {
	case "number":
		mode = 1
	case "integer":
		mode = 2
	}
	num := c.numberGroup(node, mode)
	if num != nil {
		parts = append(parts, num)
	}
	object := c.objectGroup(node, base, single == "object")
	if object != nil {
		parts = append(parts, object)
	}
	array := c.arrayGroup(node, base, single == "array")
	if array != nil {
		parts = append(parts, array)
	}
	typeInGroup := (single == "string" && str != nil) ||
		(numeric && num != nil) ||
		(single == "object" && object != nil) ||
		(single == "array" && array != nil)
	if types != nil && !typeInGroup {
		parts = slices.Insert(parts, 0, typeCheck(types))
	}
	parts = c.inPlace(node, base, parts)
	return and(parts)
}

// inPlace adds the keywords that apply to the value itself, whatever its
// type.
func (c *compiler) inPlace(node SchemaObject, base string, parts []Check) []Check {
	if values, ok := isArray(node["enum"]); ok {
		parts = append(parts, enumCheck(values))
	}
	if value, ok := node["const"]; ok {
		parts = append(parts, constCheck(value))
	}
	if all, ok := isArray(node["allOf"]); ok {
		checks := make([]Check, len(all))
		for i, s := range all {
			checks[i] = c.check(s, base)
		}
		parts = append(parts, and(checks))
	}
	if branches, ok := isArray(node["anyOf"]); ok {
		parts = append(parts, c.union(branches, base, false))
	}
	if branches, ok := isArray(node["oneOf"]); ok {
		parts = append(parts, c.union(branches, base, true))
	}
	if not, ok := node["not"]; ok {
		parts = append(parts, notCheck(c.check(not, base)))
	}
	cond, hasIf := node["if"]
	then, hasThen := node["then"]
	otherwise, hasElse := node["else"]
	if hasIf && (hasThen || hasElse) {
		thenCheck, elseCheck := always, always
		if hasThen {
			thenCheck = c.check(then, base)
		}
		if hasElse {
			elseCheck = c.check(otherwise, base)
		}
		parts = append(parts, ifCheck(c.check(cond, base), thenCheck, elseCheck))
	}
	if ref, ok := node["$ref"].(string); ok {
		parts = append(parts, c.ref(ref, base))
	}
	if ref, ok := node["$dynamicRef"].(string); c.draft != "7" && ok {
		parts = append(parts, c.dynamicRef(ref, base))
	}
	return parts
}

func (c *compiler) union(branches []any, base string, exactlyOne bool) Check {
	if check := constUnion(branches, exactlyOne); check != nil {
		return check
	}
	if check := c.tagged(branches, base); check != nil {
		return check
	}
	checks := make([]Check, len(branches))
	for i, s := range branches {
		checks[i] = c.check(s, base)
	}
	if exactlyOne {
		return oneCheck(checks)
	}
	return anyCheck(checks)
}

func (c *compiler) ref(ref, base string) Check {
	target := c.r.resolve(ref, base)
	check := c.check(target.node, target.base)
	if c.dynamic && target.base != base {
		return scopedCheck(c.scope, target.base, check)
	}
	return check
}

func (c *compiler) dynamicRef(ref, base string) Check {
	initial, name, ok := c.bookended(ref, base)
	if !ok {
		return c.ref(ref, base)
	}
	fallback := c.check(initial.node, initial.base)
	lookup := dynamicLookup(c, name, c.check)
	scope := c.scope
	return func(v any) bool {
		for _, uri := range scope.uris {
			if check, ok := lookup(uri); ok {
				return check(v)
			}
		}
		return fallback(v)
	}
}

// bookended is the initial target and anchor name of a $dynamicRef that
// resolves dynamically; false for a plain ref.
func (c *compiler) bookended(ref, base string) (resolved, string, bool) {
	initial := c.r.resolve(ref, base)
	uri := resolveURI(ref, base)
	name := ""
	if doc := documentOf(uri); len(uri) > len(doc) {
		name = uri[len(doc)+1:]
	}
	target, ok := isSchemaObject(initial.node)
	anchored := ok && target["$dynamicAnchor"] == name
	if name == "" || name[0] == '/' || !anchored {
		return resolved{}, "", false
	}
	if !c.dynamic {
		panic(restart{})
	}
	return initial, name, true
}

// dynamicLookup is resolved at run time against the dynamic scope, so a
// schema with a bookended $dynamicRef keeps its compiler.
func dynamicLookup[T any](c *compiler, name string, compile func(node any, base string) T) func(uri string) (T, bool) {
	type entry struct {
		check T
		ok    bool
	}
	found := map[string]entry{}
	return func(uri string) (T, bool) {
		key := uri + "#" + name
		e, seen := found[key]
		if !seen {
			if target, ok := c.r.dynamicAnchors[key]; ok {
				b, ok := c.r.baseOf[mapPointer(target)]
				if !ok {
					b = uri
				}
				e = entry{compile(target, b), true}
			}
			found[key] = e
		}
		return e.check, e.ok
	}
}

// tagged is anyOf/oneOf whose branches are all objects with a distinct
// required const on one key: the tag picks the branch.
func (c *compiler) tagged(branches []any, base string) Check {
	if len(branches) < 2 {
		return nil
	}
	resolvedNodes := make([]SchemaObject, 0, len(branches))
	for _, b := range branches {
		branch, ok := isSchemaObject(b)
		if !ok {
			return nil
		}
		node := any(branch)
		if ref, ok := branch["$ref"].(string); ok && len(branch) == 1 {
			node = c.r.resolve(ref, c.r.baseFor(branch, base)).node
		}
		n, ok := isSchemaObject(node)
		if !ok {
			return nil
		}
		resolvedNodes = append(resolvedNodes, n)
	}
	first, ok := isSchemaObject(resolvedNodes[0]["properties"])
	if !ok {
		return nil
	}
	for _, key := range sortedKeys(first) {
		tags := make([]any, len(resolvedNodes))
		distinct := map[any]bool{}
		usable := true
		for i, s := range resolvedNodes {
			tag, ok := tagOf(s, key)
			if !ok {
				usable = false
				break
			}
			tags[i] = tag
			distinct[valueKey(tag)] = true
		}
		if !usable || len(distinct) != len(tags) {
			continue
		}
		checks := make([]Check, len(branches))
		for i, s := range branches {
			checks[i] = c.check(s, base)
		}
		return taggedCheck(key, tags, checks)
	}
	return nil
}

func (c *compiler) stringGroup(node SchemaObject, strict bool) Check {
	min, ok := toNumber(node["minLength"])
	if !ok {
		min = 0
	}
	max, ok := toNumber(node["maxLength"])
	if !ok {
		max = math.Inf(1)
	}
	var re *regexp.Regexp
	if p, ok := node["pattern"].(string); ok {
		re = sharedRegex(p)
	}
	var format FormatCheck
	if name, ok := node["format"].(string); ok && c.formats != nil {
		format = c.formats[name]
	}
	if min == 0 && math.IsInf(max, 1) && re == nil && format == nil {
		return nil
	}
	return stringCheck(strict, min, max, re, format)
}

func (c *compiler) numberGroup(node SchemaObject, mode int) Check {
	min, hasMin := toNumber(node["minimum"])
	max, hasMax := toNumber(node["maximum"])
	xmin, hasXmin := toNumber(node["exclusiveMinimum"])
	xmax, hasXmax := toNumber(node["exclusiveMaximum"])
	multipleOf, hasMultipleOf := toNumber(node["multipleOf"])
	if !hasMin && !hasMax && !hasXmin && !hasXmax && !hasMultipleOf {
		return nil
	}
	inf := math.Inf(1)
	if !hasMin {
		min = -inf
	}
	if !hasMax {
		max = inf
	}
	if !hasXmin {
		xmin = -inf
	}
	if !hasXmax {
		xmax = inf
	}
	var m *float64
	if hasMultipleOf {
		m = &multipleOf
	}
	return numberCheck(mode, min, max, xmin, xmax, m)
}

func (c *compiler) objectGroup(node SchemaObject, base string, strict bool) Check {
	onlyCore := true
	for _, k := range objectExtras {
		if hasOwn(node, k) {
			onlyCore = false
		}
	}
	// A schema with only the core object keywords gets one closure that also
	// does the type guard.
	guard := guardNone
	if onlyCore {
		guard = guardLoose
		if strict {
			guard = guardStrict
		}
	}
	core := c.objectCore(node, base, guard)
	if core != nil && onlyCore {
		return core
	}
	var parts []Check
	if core != nil {
		parts = append(parts, core)
	}
	if names, ok := node["propertyNames"]; ok {
		parts = append(parts, propertyNamesCheck(c.check(names, base)))
	}
	minProperties, hasMin := toNumber(node["minProperties"])
	maxProperties, hasMax := toNumber(node["maxProperties"])
	if hasMin || hasMax {
		if !hasMax {
			maxProperties = math.Inf(1)
		}
		parts = append(parts, propertyCountCheck(minProperties, maxProperties))
	}
	var required []dependentRequired
	var schemas []dependentSchema
	if c.draft != "7" {
		for _, e := range entries(node["dependentRequired"]) {
			if list, ok := isArray(e.value); ok {
				required = append(required, dependentRequired{e.key, list})
			}
		}
		for _, e := range entries(node["dependentSchemas"]) {
			schemas = append(schemas, dependentSchema{e.key, c.check(e.value, base)})
		}
	}
	for _, e := range entries(node["dependencies"]) {
		if list, ok := isArray(e.value); ok {
			required = append(required, dependentRequired{e.key, list})
		} else {
			schemas = append(schemas, dependentSchema{e.key, c.check(e.value, base)})
		}
	}
	if len(required) > 0 {
		parts = append(parts, dependentRequiredCheck(required))
	}
	if len(schemas) > 0 {
		parts = append(parts, dependentSchemasCheck(schemas))
	}
	if len(parts) == 0 {
		if strict {
			return isObjectC
		}
		return nil
	}
	return guardObject(and(parts), strict)
}

func (c *compiler) objectCore(node SchemaObject, base string, guard int) Check {
	properties, _ := isSchemaObject(node["properties"])
	var required []string
	if list, ok := isArray(node["required"]); ok {
		for _, k := range list {
			if s, ok := k.(string); ok {
				required = append(required, s)
			}
		}
	}
	patterns, _ := isSchemaObject(node["patternProperties"])
	additional, hasAdditional := node["additionalProperties"]
	additionalTrue := !hasAdditional || additional == true
	keys := sortedKeys(properties)
	patternKeys := sortedKeys(patterns)
	if len(keys)+len(required)+len(patternKeys) == 0 && additionalTrue {
		return nil
	}
	objectEntries := make([]objectEntry, len(keys))
	for i, k := range keys {
		objectEntries[i] = objectEntry{k, c.check(properties[k], base), slices.Contains(required, k)}
	}
	var extraRequired []string
	for _, k := range required {
		if !hasOwn(properties, k) {
			extraRequired = append(extraRequired, k)
		}
	}
	pats := make([]patternCheck, len(patternKeys))
	for i, p := range patternKeys {
		pats[i] = patternCheck{sharedRegex(p), c.check(patterns[p], base)}
	}
	var extra Check
	if !additionalTrue {
		extra = c.check(additional, base)
	}
	if len(pats) == 0 && len(extraRequired) == 0 && (extra == nil || additional == false) {
		requiredCount := 0
		for _, k := range keys {
			if slices.Contains(required, k) {
				requiredCount++
			}
		}
		return declaredObject(objectEntries, requiredCount, additional == false, guard)
	}
	return openObject(objectEntries, keys, extraRequired, pats, extra, guard)
}

func (c *compiler) arrayGroup(node SchemaObject, base string, strict bool) Check {
	var prefix []any
	var rest any
	hasRest := false
	if items, ok := isArray(node["items"]); ok {
		prefix = items
		rest, hasRest = node["additionalItems"]
	} else {
		if items, ok := isArray(node["prefixItems"]); c.draft != "7" && ok {
			prefix = items
		}
		rest, hasRest = node["items"]
	}
	prefixChecks := make([]Check, len(prefix))
	for i, s := range prefix {
		prefixChecks[i] = c.check(s, base)
	}
	var restCheck Check
	if hasRest && rest != true {
		restCheck = c.check(rest, base)
	}
	minItems, hasMin := toNumber(node["minItems"])
	maxItems, hasMax := toNumber(node["maxItems"])
	if !hasMax {
		maxItems = math.Inf(1)
	}
	contains, hasContains := node["contains"]
	if !hasContains && node["uniqueItems"] != true && (len(prefixChecks) > 0 || restCheck != nil) {
		// The common array: one closure for the guard, the length bounds and
		// the items.
		guard := guardLoose
		if strict {
			guard = guardStrict
		}
		return listCheck(guard, minItems, maxItems, prefixChecks, restCheck)
	}
	var parts []Check
	if len(prefixChecks) > 0 || restCheck != nil {
		parts = append(parts, itemsCheck(prefixChecks, restCheck))
	}
	if hasMin || hasMax {
		parts = append(parts, lengthCheck(minItems, maxItems))
	}
	if hasContains {
		min, max := 1.0, math.Inf(1)
		if c.draft != "7" {
			if n, ok := toNumber(node["minContains"]); ok {
				min = n
			}
			if n, ok := toNumber(node["maxContains"]); ok {
				max = n
			}
		}
		parts = append(parts, containsCheck(c.check(contains, base), min, max))
	}
	if node["uniqueItems"] == true {
		parts = append(parts, uniqueCheck)
	}
	if len(parts) == 0 {
		if strict {
			return isArrayC
		}
		return nil
	}
	return guardArray(and(parts), strict)
}

// annotating is the annotating check of a schema evaluated in place (only
// below unevaluatedProperties/unevaluatedItems).
func (c *compiler) annotating(n any, base string) annotatingCheck {
	if b, ok := n.(bool); ok {
		if b {
			return annotatingTrue
		}
		return annotatingFalse
	}
	node, ok := isSchemaObject(n)
	if !ok {
		throw("A schema must be an object or a boolean, got %s", stringify(n))
	}
	key := mapPointer(node)
	if cached, ok := c.annotatingCache[key]; ok {
		return cached
	}
	slot := &annotatingSlot{}
	c.annotatingCache[key] = indirectAnnotating(slot)
	check := c.buildAnnotating(node, c.r.baseFor(node, base))
	slot.check = check
	c.annotatingCache[key] = check
	return check
}

func (c *compiler) buildAnnotating(node SchemaObject, base string) annotatingCheck {
	rest := SchemaObject{}
	annotates := false
	for k, v := range node {
		if annotatingKeywords[k] {
			annotates = true
		} else {
			rest[k] = v
		}
	}
	plain := c.plain(rest, base)
	var parts []annotatingCheck
	if annotates {
		parts = c.annotatingParts(node, base, parts)
	}
	all := ignoreAnnotations(plain)
	if len(parts) > 0 {
		all = annotateAll(plain, parts)
	}
	own := all
	if hasOwn(node, "unevaluatedProperties") || hasOwn(node, "unevaluatedItems") {
		own = isolateAnnotations(all)
	}
	if c.dynamic && c.r.isResource(node, base) {
		return scopedAnnotating(c.scope, base, own)
	}
	return own
}

func (c *compiler) annotatingParts(node SchemaObject, base string, parts []annotatingCheck) []annotatingCheck {
	additional, hasAdditional := node["additionalProperties"]
	if hasOwn(node, "properties") || hasOwn(node, "patternProperties") || hasAdditional {
		var props []propertyCheck
		for _, e := range entries(node["properties"]) {
			props = append(props, propertyCheck{e.key, c.check(e.value, base)})
		}
		var pats []patternCheck
		for _, e := range entries(node["patternProperties"]) {
			pats = append(pats, patternCheck{sharedRegex(e.key), c.check(e.value, base)})
		}
		var extra Check
		if hasAdditional {
			extra = c.check(additional, base)
		}
		parts = append(parts, annotateObject(props, pats, extra))
	}
	contains, hasContains := node["contains"]
	if hasOwn(node, "prefixItems") || hasOwn(node, "items") || hasContains {
		var prefix []any
		var rest any
		hasRest := false
		if items, ok := isArray(node["prefixItems"]); ok {
			prefix = items
		} else if items, ok := isArray(node["items"]); ok {
			prefix = items
		}
		if _, ok := isArray(node["items"]); ok {
			rest, hasRest = node["additionalItems"]
		} else {
			rest, hasRest = node["items"]
		}
		prefixChecks := make([]Check, len(prefix))
		for i, s := range prefix {
			prefixChecks[i] = c.check(s, base)
		}
		var restCheck, containsCheck Check
		if hasRest {
			restCheck = c.check(rest, base)
		}
		if hasContains {
			containsCheck = c.check(contains, base)
		}
		min, ok := toNumber(node["minContains"])
		if !ok {
			min = 1
		}
		max, ok := toNumber(node["maxContains"])
		if !ok {
			max = math.Inf(1)
		}
		parts = append(parts, annotateArray(prefixChecks, restCheck, containsCheck, min, max))
	}
	if all, ok := isArray(node["allOf"]); ok {
		for _, s := range all {
			parts = append(parts, c.annotating(s, base))
		}
	}
	for _, union := range []struct {
		keyword    string
		exactlyOne bool
	}{{"anyOf", false}, {"oneOf", true}} {
		if branches, ok := isArray(node[union.keyword]); ok {
			checks := make([]annotatingCheck, len(branches))
			for i, s := range branches {
				checks[i] = c.annotating(s, base)
			}
			parts = append(parts, annotateAny(checks, union.exactlyOne))
		}
	}
	if cond, ok := node["if"]; ok {
		var then, otherwise annotatingCheck
		if s, ok := node["then"]; ok {
			then = c.annotating(s, base)
		}
		if s, ok := node["else"]; ok {
			otherwise = c.annotating(s, base)
		}
		parts = append(parts, annotateIf(c.annotating(cond, base), then, otherwise))
	}
	if ref, ok := node["$ref"].(string); ok {
		parts = append(parts, c.annotatingRef(ref, base))
	}
	if ref, ok := node["$dynamicRef"].(string); ok {
		parts = append(parts, c.annotatingDynamicRef(ref, base))
	}
	for _, e := range entries(node["dependentSchemas"]) {
		parts = append(parts, annotateDependent(e.key, c.annotating(e.value, base)))
	}
	if s, ok := node["unevaluatedProperties"]; ok {
		parts = append(parts, unevaluatedProperties(c.check(s, base)))
	}
	if s, ok := node["unevaluatedItems"]; ok {
		parts = append(parts, unevaluatedItems(c.check(s, base)))
	}
	return parts
}

func (c *compiler) annotatingRef(ref, base string) annotatingCheck {
	target := c.r.resolve(ref, base)
	check := c.annotating(target.node, target.base)
	if c.dynamic && target.base != base {
		return scopedAnnotating(c.scope, target.base, check)
	}
	return check
}

func (c *compiler) annotatingDynamicRef(ref, base string) annotatingCheck {
	initial, name, ok := c.bookended(ref, base)
	if !ok {
		return c.annotatingRef(ref, base)
	}
	fallback := c.annotating(initial.node, initial.base)
	lookup := dynamicLookup(c, name, c.annotating)
	scope := c.scope
	return func(v any, a *annotations) bool {
		for _, uri := range scope.uris {
			if check, ok := lookup(uri); ok {
				return check(v, a)
			}
		}
		return fallback(v, a)
	}
}

// neutralKeywords never affect a check.
var neutralKeywords = map[string]bool{
	"$schema":          true,
	"$comment":         true,
	"title":            true,
	"description":      true,
	"default":          true,
	"examples":         true,
	"deprecated":       true,
	"readOnly":         true,
	"writeOnly":        true,
	"$defs":            true,
	"definitions":      true,
	"contentEncoding":  true,
	"contentMediaType": true,
	"minContains":      true,
	"maxContains":      true,
	"$vocabulary":      true,
}

// objectExtras are the object keywords besides the core (properties,
// required, patternProperties, additionalProperties).
var objectExtras = []string{
	"propertyNames",
	"minProperties",
	"maxProperties",
	"dependentRequired",
	"dependentSchemas",
	"dependencies",
}

// annotatingKeywords are the keywords an annotating check handles itself;
// every other keyword compiles into its plain part.
var annotatingKeywords = map[string]bool{
	"properties":            true,
	"patternProperties":     true,
	"additionalProperties":  true,
	"prefixItems":           true,
	"items":                 true,
	"additionalItems":       true,
	"contains":              true,
	"minContains":           true,
	"maxContains":           true,
	"allOf":                 true,
	"anyOf":                 true,
	"oneOf":                 true,
	"if":                    true,
	"then":                  true,
	"else":                  true,
	"$ref":                  true,
	"$dynamicRef":           true,
	"dependentSchemas":      true,
	"unevaluatedProperties": true,
	"unevaluatedItems":      true,
}

// constUnion is anyOf/oneOf whose branches are all {const: primitive}: an
// enum (distinct values make oneOf the same).
func constUnion(branches []any, exactlyOne bool) Check {
	var values []any
	for _, b := range branches {
		branch, ok := isSchemaObject(b)
		if !ok || !hasOwn(branch, "const") {
			return nil
		}
		for k := range branch {
			if k != "const" && !neutralKeywords[k] {
				return nil
			}
		}
		value := branch["const"]
		if !isPrimitive(value) {
			return nil
		}
		if exactlyOne && slices.ContainsFunc(values, func(x any) bool { return same(x, value) }) {
			return nil
		}
		values = append(values, value)
	}
	return enumCheck(values)
}

// tagOf is the tag of a tagged-union branch: a primitive const on a
// required property of an object schema.
func tagOf(branch SchemaObject, key string) (any, bool) {
	required, ok := isArray(branch["required"])
	if branch["type"] != "object" || !ok || !slices.Contains(required, any(key)) {
		return nil, false
	}
	properties, _ := isSchemaObject(branch["properties"])
	tag, ok := isSchemaObject(properties[key])
	if !ok || !hasOwn(tag, "const") || !isPrimitive(tag["const"]) {
		return nil, false
	}
	return tag["const"], true
}

type entry struct {
	key   string
	value any
}

// entries are the members of a schema object, by name.
func entries(value any) []entry {
	o, ok := isSchemaObject(value)
	if !ok {
		return nil
	}
	out := make([]entry, 0, len(o))
	for _, k := range sortedKeys(o) {
		out = append(out, entry{k, o[k]})
	}
	return out
}
