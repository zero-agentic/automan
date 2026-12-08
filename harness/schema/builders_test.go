package schema_test

import (
	"encoding/json"
	"testing"

	"github.com/zero-agentic/automan/harness/schema"
)

// The builders: the JSON Schema they produce, and how they compile.

func TestBuilders(t *testing.T) {
	t.Run("produce plain JSON Schema", func(t *testing.T) {
		s := schema.Obj(schema.Properties{
			"path":   schema.Str(obj{"description": "File path", "minLength": 1}),
			"offset": schema.Opt(schema.Int(obj{"minimum": 1})),
			"mode":   schema.OneOf(arr{"read", "write"}),
		})
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, fromJSON(t, string(data)), fromJSON(t, `{
			"type": "object",
			"properties": {
				"path": {"type": "string", "description": "File path", "minLength": 1},
				"offset": {"type": "integer", "minimum": 1},
				"mode": {"enum": ["read", "write"]}
			},
			"required": ["mode", "path"],
			"additionalProperties": false
		}`))
	})

	t.Run("produce every leaf", func(t *testing.T) {
		equal(t, []schema.Schema{schema.Str(), schema.Num(), schema.Int(), schema.Bool(), schema.Nul(), schema.Unknown(), schema.Lit(3)}, []schema.Schema{
			{"type": "string"},
			{"type": "number"},
			{"type": "integer"},
			{"type": "boolean"},
			{"type": "null"},
			{},
			{"const": 3},
		})
		equal(t, schema.Arr(schema.Str(), obj{"maxItems": 2}), schema.Schema{"type": "array", "items": obj{"type": "string"}, "maxItems": 2})
		equal(t, schema.Map(schema.Num()), schema.Schema{"type": "object", "additionalProperties": obj{"type": "number"}})
		equal(t, schema.Tuple([]schema.Schema{schema.Str(), schema.Num()}), schema.Schema{
			"type":        "array",
			"prefixItems": arr{obj{"type": "string"}, obj{"type": "number"}},
			"items":       false,
			"minItems":    2,
		})
		equal(t, schema.Nullable(schema.Str()), schema.Schema{"anyOf": arr{obj{"type": "string"}, obj{"type": "null"}}})
		equal(t, schema.Obj(schema.Properties{"a": schema.Str()}, obj{"open": true}), schema.Schema{
			"type":       "object",
			"properties": obj{"a": obj{"type": "string"}},
			"required":   arr{"a"},
		})
	})

	t.Run("build a recursive schema that checks every level", func(t *testing.T) {
		tree := schema.Recursive("Tree", func(self schema.Schema) schema.Schema {
			return schema.Obj(schema.Properties{"name": schema.Str(), "children": schema.Arr(self)})
		})
		equal(t, tree, schema.Schema{
			"type":                 "object",
			"properties":           obj{"name": obj{"type": "string"}, "children": obj{"type": "array", "items": obj{"$ref": "Tree"}}},
			"required":             arr{"children", "name"},
			"additionalProperties": false,
			"$id":                  "Tree",
		})
		v := compile(t, tree)
		equal(t, v.Check(obj{"name": "a", "children": arr{obj{"name": "b", "children": arr{}}}}), true)
		deep := obj{"name": "a", "children": arr{obj{"name": "b", "children": arr{obj{"name": 1, "children": arr{}}}}}}
		equal(t, v.Errors(deep), errs{{Path: "/children/0/children/0/name", Keyword: "type", Message: "expected string, got integer"}})
	})

	t.Run("nest recursive schemas with distinct ids inside other schemas", func(t *testing.T) {
		tree := schema.Recursive("Tree", func(self schema.Schema) schema.Schema {
			return schema.Obj(schema.Properties{"name": schema.Str(), "children": schema.Arr(self)})
		})
		list := schema.Recursive("List", func(self schema.Schema) schema.Schema {
			return schema.Obj(schema.Properties{"value": schema.Num(), "next": schema.Nullable(self)})
		})
		v := compile(t, schema.Obj(schema.Properties{"tree": tree, "list": schema.Opt(list)}))
		root := obj{"name": "a", "children": arr{obj{"name": "b", "children": arr{}}}}
		equal(t, v.Check(obj{"tree": root, "list": obj{"value": 1, "next": obj{"value": 2, "next": nil}}}), true)
		equal(t, v.Check(obj{"tree": root, "list": obj{"value": 1, "next": obj{"value": "2", "next": nil}}}), false)
		equal(t, v.Check(obj{"tree": obj{"name": "a", "children": arr{obj{"name": "b", "children": arr{obj{"name": 3}}}}}}), false)
	})

	t.Run("compile into checks with the declared semantics", func(t *testing.T) {
		v := compile(t, schema.Obj(schema.Properties{
			"name": schema.Str(obj{"minLength": 1}),
			"tags": schema.Opt(schema.Arr(schema.Str(), obj{"uniqueItems": true})),
		}))
		equal(t, v.Check(obj{"name": "a"}), true)
		equal(t, v.Check(obj{"name": "a", "tags": arr{"x", "y"}}), true)
		equal(t, v.Errors(obj{"name": "", "tags": arr{"x", "x"}, "other": 1}), errs{
			{Path: "/name", Keyword: "minLength", Message: "expected at least 1 characters"},
			{Path: "/tags", Keyword: "uniqueItems", Message: "expected unique items"},
			{Path: "/other", Keyword: "additionalProperties", Message: "unknown field"},
		})
	})
}

// Equal: JSON equality, as TypeBox's Value.Equal compares.
func TestEqual(t *testing.T) {
	cases := []struct {
		a, b any
		want bool
	}{
		{1, 1, true},
		{1, 1.0, true},
		{"a", "b", false},
		{nil, nil, true},
		{obj{"a": 1, "b": arr{1, obj{"c": 2}}}, obj{"b": arr{1, obj{"c": 2}}, "a": 1}, true},
		{obj{"a": 1}, obj{"a": 1, "b": 2}, false},
		{arr{1, 2}, arr{2, 1}, false},
		{arr{1}, obj{"0": 1}, false},
		{obj{}, arr{}, false},
	}
	for _, c := range cases {
		if got := schema.Equal(c.a, c.b); got != c.want {
			t.Errorf("Equal(%v, %v) = %v", c.a, c.b, got)
		}
	}
}
