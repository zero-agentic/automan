package schema

import "maps"

// Schema builders: short functions that return plain JSON Schema objects.
// The objects are ordinary data: they marshal with encoding/json and compile
// with Compile like any other schema. Every builder takes annotations
// (title, description, examples, deprecated, default) and its own keywords
// as options, merged in order; a default is an annotation, and validation
// never inserts it.

// Schema is a JSON Schema object.
type Schema = map[string]any

func with(schema Schema, options []Schema) Schema {
	for _, o := range options {
		maps.Copy(schema, o)
	}
	return schema
}

// Str is a string, with optional length bounds (in code points), pattern
// and format.
func Str(options ...Schema) Schema { return with(Schema{"type": "string"}, options) }

// Num is a number within optional bounds.
func Num(options ...Schema) Schema { return with(Schema{"type": "number"}, options) }

// Int is an integer within optional bounds.
func Int(options ...Schema) Schema { return with(Schema{"type": "integer"}, options) }

// Bool is a boolean.
func Bool(options ...Schema) Schema { return with(Schema{"type": "boolean"}, options) }

// Nul is null.
func Nul(options ...Schema) Schema { return with(Schema{"type": "null"}, options) }

// Unknown is any value.
func Unknown(options ...Schema) Schema { return with(Schema{}, options) }

// Lit is exactly value (a string, number, boolean or nil).
func Lit(value any, options ...Schema) Schema { return with(Schema{"const": value}, options) }

// OneOf is one of the given values.
func OneOf(values []any, options ...Schema) Schema { return with(Schema{"enum": values}, options) }

// Union is any of the given schemas. A union of objects tagged by a Lit
// property is checked by the tag: only the branch it selects runs, and its
// errors are the ones reported.
func Union(schemas []Schema, options ...Schema) Schema {
	return with(Schema{"anyOf": list(schemas)}, options)
}

// Nullable is schema or null.
func Nullable(schema Schema, options ...Schema) Schema {
	return with(Schema{"anyOf": []any{schema, Schema{"type": "null"}}}, options)
}

// Arr is an array of items, with optional length bounds and unique items.
func Arr(items Schema, options ...Schema) Schema {
	return with(Schema{"type": "array", "items": items}, options)
}

// Tuple is a fixed-length array whose items match items in order.
func Tuple(items []Schema, options ...Schema) Schema {
	return with(Schema{"type": "array", "prefixItems": list(items), "items": false, "minItems": len(items)}, options)
}

// Map is an object with string keys and values of value (a record).
func Map(value Schema, options ...Schema) Schema {
	return with(Schema{"type": "object", "additionalProperties": value}, options)
}

// Recursive is a schema that contains itself, as a tree's children are
// trees: build receives a reference to the schema it returns. id becomes
// the schema's $id and the target of the reference, so it must be unique
// among the recursive schemas within one schema.
func Recursive(id string, build func(self Schema) Schema) Schema {
	schema := maps.Clone(build(Schema{"$ref": id}))
	schema["$id"] = id
	return schema
}

// Optional is an optional property of Obj.
type Optional struct{ Schema Schema }

// Opt marks an Obj property as optional.
func Opt(schema Schema) Optional { return Optional{schema} }

// Properties are the properties of Obj: a Schema or an Optional per name.
type Properties = map[string]any

// Obj is a closed object: the given properties (required unless Opt) and
// no others. The option "open": true allows other properties, as tool
// schemas from other systems often do.
func Obj(properties Properties, options ...Schema) Schema {
	annotations := with(Schema{}, options)
	open := annotations["open"] == true
	delete(annotations, "open")
	props := Schema{}
	var required []any
	for _, name := range sortedKeys(properties) {
		if o, ok := properties[name].(Optional); ok {
			props[name] = o.Schema
		} else {
			props[name] = properties[name]
			required = append(required, name)
		}
	}
	schema := Schema{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	if !open {
		schema["additionalProperties"] = false
	}
	return with(schema, []Schema{annotations})
}

func list(schemas []Schema) []any {
	out := make([]any, len(schemas))
	for i, s := range schemas {
		out[i] = s
	}
	return out
}
