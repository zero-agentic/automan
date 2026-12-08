package schema

import (
	"net/url"
	"strconv"
	"strings"
	"unsafe"
)

// Reference resolution of one compile: schema resources, anchors and JSON
// Pointers over the root schema and the registered documents. A resolver
// lives only while a schema compiles (or while its errors are explained).

// resolved is a schema and the base URI its references resolve against.
type resolved struct {
	node any
	base string
}

// defaultBase is the base URI of a root schema without $id; relative
// references resolve against it.
const defaultBase = "https://json-schema.invalid/root.json"

// resolver resolves references in the root schema and the registered
// documents. The schema is indexed on the first reference or the first $id
// a walker meets, so a schema with neither is never walked for identifiers.
type resolver struct {
	draft string
	// rootBase is the base URI the root schema is walked from; walkers apply
	// the root's own $id through baseFor.
	rootBase string
	// baseOf is a schema object's base URI as it was indexed.
	baseOf map[unsafe.Pointer]string
	// dynamicAnchors are the URIs (with a #name fragment) of every
	// $dynamicAnchor, to its schema.
	dynamicAnchors   map[string]SchemaObject
	root             JsonSchema
	options          CompileOptions
	registry         map[string]JsonSchema
	rejectUnresolved bool
	// unresolved are the references that named nothing and resolved to false
	// (with UnresolvedRefs "reject").
	unresolved map[string]bool
	resources  map[string]any
	anchors    map[string]SchemaObject
	indexed    bool
}

func newResolver(root JsonSchema, options CompileOptions) *resolver {
	draft := "2020-12"
	if options.Draft == "7" {
		draft = "7"
	}
	return &resolver{
		draft:            draft,
		rootBase:         defaultBase,
		baseOf:           map[unsafe.Pointer]string{},
		dynamicAnchors:   map[string]SchemaObject{},
		root:             root,
		options:          options,
		registry:         map[string]JsonSchema{},
		rejectUnresolved: options.UnresolvedRefs == "reject",
		unresolved:       map[string]bool{},
		resources:        map[string]any{},
		anchors:          map[string]SchemaObject{},
	}
}

// baseFor is the base URI of node, whose parent has base: its $id changes
// it, unless draft 7 makes the $id inert. Once the schema is indexed, the
// indexed base (a resolved reference target already has its own).
func (r *resolver) baseFor(node SchemaObject, base string) string {
	if indexed, ok := r.baseOf[mapPointer(node)]; ok {
		return indexed
	}
	id, ok := node["$id"].(string)
	if !ok {
		return base
	}
	// Index before applying an $id: a caller's base may already include it,
	// and the index applies it once.
	if !r.indexed {
		r.ensureIndexed()
		if indexed, ok := r.baseOf[mapPointer(node)]; ok {
			return indexed
		}
	}
	if _, ref := node["$ref"].(string); r.draft == "7" && (ref || strings.HasPrefix(id, "#")) {
		return base
	}
	return documentOf(resolveURI(id, base))
}

// ensureIndexed indexes the root schema and the registered documents' URIs
// (once).
func (r *resolver) ensureIndexed() {
	if r.indexed {
		return
	}
	r.indexed = true
	for uri, schema := range r.options.Schemas {
		r.registry[documentOf(resolveURI(uri, defaultBase))] = schema
	}
	r.resources[defaultBase] = r.root
	r.index(r.root, defaultBase)
}

// resolve is the schema a reference names, with the base URI it compiles
// under. It throws if the reference names nothing, or, with UnresolvedRefs
// "reject", resolves to false, the schema no value passes.
func (r *resolver) resolve(ref, base string) resolved {
	r.ensureIndexed()
	if !r.rejectUnresolved {
		return r.find(ref, base)
	}
	target, err := catch(func() resolved { return r.find(ref, base) })
	if err != nil {
		r.unresolved[resolveURI(ref, base)] = true
		return resolved{node: false, base: base}
	}
	return target
}

// isUnresolved reports whether ref, from base, named nothing and resolved
// to false.
func (r *resolver) isUnresolved(ref, base string) bool {
	return r.unresolved[resolveURI(ref, base)]
}

func (r *resolver) find(ref, base string) resolved {
	uri := resolveURI(ref, base)
	doc := documentOf(uri)
	fragment := ""
	if len(uri) > len(doc) {
		f, err := url.PathUnescape(uri[len(doc)+1:])
		if err != nil {
			throw("URI malformed")
		}
		fragment = f
	}
	root, ok := r.resources[doc]
	if !ok {
		root, ok = r.load(doc)
	}
	if !ok {
		throw("Unresolved $ref %s (no schema registered for %s)", ref, doc)
	}
	if fragment == "" {
		return resolved{node: root, base: doc}
	}
	if strings.HasPrefix(fragment, "/") {
		return r.pointer(root, doc, fragment)
	}
	target, ok := r.anchors[doc+"#"+fragment]
	if !ok {
		throw("Unresolved $ref %s (no anchor %s in %s)", ref, fragment, doc)
	}
	b, ok := r.baseOf[mapPointer(target)]
	if !ok {
		b = doc
	}
	return resolved{node: target, base: b}
}

// isResource reports whether node is the root of the schema resource at
// base.
func (r *resolver) isResource(node SchemaObject, base string) bool {
	r.ensureIndexed()
	m, ok := r.resources[base].(map[string]any)
	return ok && mapPointer(m) == mapPointer(node)
}

// index walks only keywords that hold subschemas: an $id inside enum, const
// or an unknown keyword names nothing.
func (r *resolver) index(n any, base string) {
	node, ok := isSchemaObject(n)
	if !ok {
		return
	}
	if _, ok := r.baseOf[mapPointer(node)]; ok {
		return
	}
	b := base
	// In draft 7 a $ref makes every sibling keyword, $id included, inert.
	_, hasRef := node["$ref"].(string)
	refOnly := r.draft == "7" && hasRef
	if id, ok := node["$id"].(string); !refOnly && ok {
		if r.draft == "7" && strings.HasPrefix(id, "#") {
			r.anchors[documentOf(b)+id] = node
		} else {
			uri := resolveURI(id, b)
			b = documentOf(uri)
			r.resources[b] = node
			if len(uri) > len(b)+1 {
				r.anchors[uri] = node
			}
		}
	}
	r.baseOf[mapPointer(node)] = b
	if refOnly {
		return
	}
	if r.draft != "7" {
		if anchor, ok := node["$anchor"].(string); ok {
			r.anchors[b+"#"+anchor] = node
		}
		if anchor, ok := node["$dynamicAnchor"].(string); ok {
			r.anchors[b+"#"+anchor] = node
			r.dynamicAnchors[b+"#"+anchor] = node
		}
	}
	for _, key := range schemaKeywords {
		r.index(node[key], b)
	}
	for _, key := range mapKeywords {
		if m, ok := isSchemaObject(node[key]); ok {
			for _, k := range sortedKeys(m) {
				r.index(m[k], b)
			}
		}
	}
	for _, key := range arrayKeywords {
		if list, ok := isArray(node[key]); ok {
			for _, s := range list {
				r.index(s, b)
			}
		}
	}
}

func (r *resolver) load(doc string) (any, bool) {
	schema, ok := r.registry[doc]
	if !ok {
		return nil, false
	}
	r.resources[doc] = schema
	r.index(schema, doc)
	return schema, true
}

func (r *resolver) pointer(root any, base, fragment string) resolved {
	node := root
	b := base
	for _, raw := range strings.Split(fragment, "/")[1:] {
		key := strings.ReplaceAll(strings.ReplaceAll(raw, "~1", "/"), "~0", "~")
		var next any
		found := false
		if o, ok := isObject(node); ok {
			next, found = o[key]
		} else if a, ok := isArray(node); ok {
			if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(a) && strconv.Itoa(i) == key {
				next, found = a[i], true
			}
		}
		if !found {
			throw("Unresolved $ref #%s in %s", fragment, base)
		}
		node = next
		if o, ok := isObject(node); ok {
			if ob, ok := r.baseOf[mapPointer(o)]; ok {
				b = ob
			}
		}
	}
	return resolved{node: node, base: b}
}

var schemaKeywords = []string{
	"additionalProperties",
	"propertyNames",
	"contains",
	"not",
	"if",
	"then",
	"else",
	"unevaluatedProperties",
	"unevaluatedItems",
	"additionalItems",
	"contentSchema",
	"items",
}

var mapKeywords = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies"}

var arrayKeywords = []string{"allOf", "anyOf", "oneOf", "prefixItems", "items"}

// isSchemaObject reports whether value is a schema object (not true/false,
// an array or a primitive).
func isSchemaObject(value any) (SchemaObject, bool) {
	return isObject(value)
}

// resolveURI is ref resolved against base, as a WHATWG URL parser does.
// URNs and other bases without a hierarchy take fragment-only references.
func resolveURI(ref, base string) string {
	if u, ok := parseURL(ref, base); ok {
		return u
	}
	if strings.HasPrefix(ref, "#") {
		return documentOf(base) + ref
	}
	return ref
}

// parseURL is new URL(ref, base).href on net/url: false where the WHATWG
// parser throws.
func parseURL(ref, base string) (string, bool) {
	b, err := url.Parse(base)
	if err != nil || b.Scheme == "" {
		return "", false
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", false
	}
	if r.Scheme == "" && b.Opaque != "" && (r.Path != "" || r.Opaque != "" || r.Host != "" || r.RawQuery != "" || r.ForceQuery) {
		return "", false
	}
	u := b.ResolveReference(r)
	if special[u.Scheme] && u.Opaque == "" {
		u.Host = strings.ToLower(u.Host)
		if u.Path == "" {
			u.Path = "/"
		}
	}
	return u.String(), true
}

var special = map[string]bool{"http": true, "https": true, "ws": true, "wss": true, "ftp": true, "file": true}

// documentOf is uri without its fragment.
func documentOf(uri string) string {
	if hash := strings.IndexByte(uri, '#'); hash >= 0 {
		return uri[:hash]
	}
	return uri
}
