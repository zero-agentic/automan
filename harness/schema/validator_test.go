package schema_test

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/schema"
)

// Compile and Validator: checks, errors, values, options and schemas from
// other sources.

type obj = map[string]any
type arr = []any
type errs = []schema.ValidationError

func compile(t *testing.T, s any, options ...schema.CompileOptions) *schema.Validator {
	t.Helper()
	var o schema.CompileOptions
	if len(options) > 0 {
		o = options[0]
	}
	v, err := schema.Compile(s, o)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("got  %s (%#v)\nwant %s (%#v)", g, got, w, want)
	}
}

// fromJSON is a value as encoding/json decodes it.
func fromJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

var readTool = obj{
	"type":                 "object",
	"properties":           obj{"path": obj{"type": "string"}, "offset": obj{"type": "integer", "minimum": 1}},
	"required":             arr{"path"},
	"additionalProperties": false,
}

var block = obj{
	"anyOf": arr{
		obj{
			"type":                 "object",
			"properties":           obj{"kind": obj{"const": "text"}, "text": obj{"type": "string"}},
			"required":             arr{"kind", "text"},
			"additionalProperties": false,
		},
		obj{
			"type":                 "object",
			"properties":           obj{"kind": obj{"const": "image"}, "width": obj{"type": "integer", "minimum": 0}},
			"required":             arr{"kind", "width"},
			"additionalProperties": false,
		},
	},
}

func TestErrors(t *testing.T) {
	t.Run("reports a missing field and an unknown field at the field", func(t *testing.T) {
		equal(t, compile(t, readTool).Errors(obj{"offset": 0, "extra": true}), errs{
			{Path: "/path", Keyword: "required", Message: "missing"},
			{Path: "/offset", Keyword: "minimum", Message: "expected >= 1"},
			{Path: "/extra", Keyword: "additionalProperties", Message: "unknown field"},
		})
	})

	t.Run("is empty for a valid value", func(t *testing.T) {
		equal(t, compile(t, readTool).Errors(obj{"path": "a.ts"}), errs(nil))
	})

	t.Run("reports the branch a tagged union's tag selects", func(t *testing.T) {
		v := compile(t, obj{"type": "array", "items": block})
		equal(t, v.Errors(arr{obj{"kind": "text", "text": "a"}, obj{"kind": "image", "width": -1}}), errs{
			{Path: "/1/width", Keyword: "minimum", Message: "expected >= 0"},
		})
		equal(t, v.Errors(arr{obj{"kind": "video"}}), errs{
			{Path: "/0/kind", Keyword: "anyOf", Message: `expected one of ["text","image"]`},
		})
	})

	t.Run("escapes ~ and / in paths as JSON Pointer does", func(t *testing.T) {
		v := compile(t, obj{"type": "object", "properties": obj{"a/b~c": obj{"type": "string"}}})
		equal(t, v.Errors(obj{"a/b~c": 1}), errs{{Path: "/a~1b~0c", Keyword: "type", Message: "expected string, got integer"}})
	})

	t.Run("follows $ref into the referenced schema", func(t *testing.T) {
		v := compile(t, obj{
			"$defs": obj{"point": obj{"type": "object", "properties": obj{"x": obj{"type": "number"}}, "required": arr{"x"}}},
			"type":  "array",
			"items": obj{"$ref": "#/$defs/point"},
		})
		equal(t, v.Errors(arr{obj{"x": 1}, obj{}}), errs{{Path: "/1/x", Keyword: "required", Message: "missing"}})
	})
}

func TestValues(t *testing.T) {
	t.Run("does not accept every value for a type named like an Object.prototype member", func(t *testing.T) {
		equal(t, compile(t, obj{"type": "constructor"}).Check(1), false)
	})

	t.Run("rejects NaN and Infinity as a number or an integer, with or without bounds", func(t *testing.T) {
		schemas := []obj{
			{"type": "number"},
			{"type": "integer"},
			{"type": "number", "minimum": 0},
			{"type": arr{"number", "string"}},
			{"anyOf": arr{obj{"type": "number"}, obj{"type": "null"}}},
			{"type": "object", "properties": obj{"a": obj{"type": "number"}}},
		}
		for _, s := range schemas {
			v := compile(t, s)
			for _, n := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
				var value any = n
				if s["type"] == "object" {
					value = obj{"a": n}
				}
				if v.Check(value) {
					t.Errorf("%v accepts %v", s, n)
				}
			}
		}
		equal(t, compile(t, obj{"type": "number"}).Errors(math.NaN()), errs{{Path: "", Keyword: "type", Message: "expected number, got NaN"}})
	})

	t.Run("takes Go's numbers and slices as JSON numbers and arrays", func(t *testing.T) {
		v := compile(t, obj{
			"type":       "object",
			"properties": obj{"n": obj{"type": "integer", "maximum": int64(3)}, "tags": obj{"type": "array", "items": obj{"enum": []string{"a", "b"}}}},
			"required":   []string{"n"},
		})
		equal(t, v.Check(obj{"n": uint8(3), "tags": []string{"a"}}), true)
		equal(t, v.Check(obj{"n": json.Number("3")}), true)
		equal(t, v.Check(obj{"n": float32(3.5)}), false)
		equal(t, v.Check(obj{"tags": []string{"c"}}), false)
	})
}

func TestOptions(t *testing.T) {
	t.Run("treats format as an annotation unless formats are given", func(t *testing.T) {
		s := obj{"type": "string", "format": "email"}
		equal(t, compile(t, s).Check("not an email"), true)
		equal(t, compile(t, s, schema.CompileOptions{Formats: schema.Formats}).Check("not an email"), false)
		equal(t, compile(t, s, schema.CompileOptions{Formats: schema.Formats}).Check("a@example.com"), true)
	})

	t.Run("resolves $ref to registered documents", func(t *testing.T) {
		point := obj{"type": "object", "properties": obj{"x": obj{"type": "number"}}, "required": arr{"x"}}
		v := compile(t, obj{"$ref": "https://example.com/point.json"}, schema.CompileOptions{Schemas: map[string]any{"https://example.com/point.json": point}})
		equal(t, v.Check(obj{"x": 1}), true)
		equal(t, v.Check(obj{}), false)
	})

	t.Run("fails for a $ref that names nothing", func(t *testing.T) {
		for _, ref := range []string{"https://example.com/missing.json", "#/$defs/missing"} {
			if _, err := schema.Compile(obj{"$ref": ref}, schema.CompileOptions{}); err == nil || !strings.Contains(err.Error(), "Unresolved $ref") {
				t.Errorf("%s: %v", ref, err)
			}
		}
	})

	t.Run("applies draft 7 semantics: $ref overrides its siblings", func(t *testing.T) {
		s := obj{"definitions": obj{"s": obj{"type": "string"}}, "$ref": "#/definitions/s", "maxLength": 1}
		equal(t, compile(t, s, schema.CompileOptions{Draft: "7"}).Check("ab"), true)
		equal(t, compile(t, s).Check("ab"), false)
	})
}

func TestSchemas(t *testing.T) {
	t.Run("compiles TypeBox schemas as they are", func(t *testing.T) {
		v := compile(t, fromJSON(t, `{"type":"object","required":["name","tags"],"properties":{"name":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}}`))
		equal(t, v.Check(obj{"name": "a", "tags": arr{}}), true)
		equal(t, v.Errors(obj{"name": "a", "tags": arr{1}}), errs{{Path: "/tags/0", Keyword: "type", Message: "expected string, got integer"}})
	})

	t.Run("never modifies a schema", func(t *testing.T) {
		s := obj{"anyOf": block["anyOf"], "$defs": obj{"s": obj{"type": "string", "pattern": "^a"}}}
		before, _ := json.Marshal(s)
		v := compile(t, s)
		equal(t, v.Check(obj{"kind": "text", "text": "x"}), true)
		equal(t, len(v.Errors(obj{"kind": "image", "width": -1})), 1)
		after, _ := json.Marshal(s)
		equal(t, string(after), string(before))
	})

	t.Run("compiles a recursive schema", func(t *testing.T) {
		tree := obj{
			"type":       "object",
			"properties": obj{"value": obj{"type": "number"}, "children": obj{"type": "array", "items": obj{"$ref": "#"}}},
			"required":   arr{"value"},
		}
		v := compile(t, tree)
		equal(t, v.Check(obj{"value": 1, "children": arr{obj{"value": 2, "children": arr{obj{"value": 3}}}}}), true)
		equal(t, v.Errors(obj{"value": 1, "children": arr{obj{"value": 2, "children": arr{obj{}}}}}), errs{
			{Path: "/children/0/children/0/value", Keyword: "required", Message: "missing"},
		})
	})

	t.Run("applies a relative root $id once when resolving local references", func(t *testing.T) {
		s := obj{
			"$id":        "schemas/tool.json",
			"type":       "object",
			"properties": obj{"count": obj{"$ref": "#/$defs/count"}},
			"required":   arr{"count"},
			"$defs":      obj{"count": obj{"type": "integer"}},
		}
		equal(t, compile(t, s).Check(obj{"count": 2}), true)
		v := compile(t, s, schema.CompileOptions{UnresolvedRefs: "reject"})
		equal(t, v.Check(obj{"count": 2}), true)
		equal(t, v.Errors(obj{"count": "a"}), errs{{Path: "/count", Keyword: "type", Message: "expected integer, got string"}})
		equal(t, compile(t, s, schema.CompileOptions{Coerce: true}).Parse(obj{"count": "2"}), schema.ParseResult{OK: true, Value: obj{"count": 2.0}})
	})

	t.Run("applies a relative root $id once in schemas with unevaluated keywords", func(t *testing.T) {
		props := obj{
			"$id":                   "schemas/tool.json",
			"type":                  "object",
			"properties":            obj{"count": obj{"$ref": "#/$defs/count"}},
			"$defs":                 obj{"count": obj{"type": "integer"}},
			"unevaluatedProperties": false,
		}
		v := compile(t, props, schema.CompileOptions{UnresolvedRefs: "reject"})
		equal(t, v.Check(obj{"count": 2}), true)
		equal(t, v.Errors(obj{"count": 2, "extra": 1}), errs{{Path: "/extra", Keyword: "unevaluatedProperties", Message: "unknown field"}})
		items := obj{
			"$id":              "schemas/list.json",
			"type":             "array",
			"prefixItems":      arr{obj{"$ref": "#/$defs/count"}},
			"$defs":            obj{"count": obj{"type": "integer"}},
			"unevaluatedItems": false,
		}
		equal(t, compile(t, items, schema.CompileOptions{UnresolvedRefs: "reject"}).Check(arr{2}), true)
		equal(t, compile(t, items).Check(arr{2, 3}), false)
	})

	t.Run("explains errors under nested resources with a relative $id", func(t *testing.T) {
		cloned := obj{
			"$id":   "https://example.com/root.json",
			"allOf": arr{obj{"$ref": "#/$defs/child"}},
			"$defs": obj{
				"child": obj{
					"$id":                   "schemas/tool.json",
					"$ref":                  "#/$defs/props",
					"unevaluatedProperties": false,
					"$defs":                 obj{"props": obj{"properties": obj{"count": obj{"type": "integer"}}}},
				},
			},
		}
		equal(t, compile(t, cloned).Errors(obj{"count": 2, "extra": 1}), errs{
			{Path: "/extra", Keyword: "unevaluatedProperties", Message: "unknown field"},
		})
		branch := obj{
			"$id":   "https://example.com/root.json",
			"anyOf": arr{obj{"$id": "a/b.json", "$ref": "#/$defs/n", "$defs": obj{"n": obj{"type": "integer"}}}, obj{"type": "boolean"}},
		}
		equal(t, compile(t, branch).Errors(obj{}), errs{{Path: "", Keyword: "type", Message: "expected integer, got object"}})
	})

	t.Run("fails for a malformed schema", func(t *testing.T) {
		_, err := schema.Compile(obj{"properties": obj{"a": 1}}, schema.CompileOptions{})
		if err == nil || !strings.Contains(err.Error(), "must be an object or a boolean") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestUnresolvedReferences(t *testing.T) {
	dangling := obj{"type": "object", "properties": obj{"t": obj{"$ref": "#/definitions/Missing"}}}
	external := obj{"type": "object", "properties": obj{"t": obj{"$ref": "https://example.com/schemas/t.json"}}}
	reject := schema.CompileOptions{UnresolvedRefs: "reject"}

	t.Run("fail the compile, by default", func(t *testing.T) {
		for s, want := range map[*obj]string{&dangling: "Unresolved $ref #/definitions/Missing", &external: "Unresolved $ref https://example.com/schemas/t.json"} {
			if _, err := schema.Compile(*s, schema.CompileOptions{}); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want %s", err, want)
			}
		}
	})

	t.Run("reject only values at their place with UnresolvedRefs reject", func(t *testing.T) {
		for _, s := range []obj{dangling, external} {
			v := compile(t, s, reject)
			equal(t, v.Check(obj{}), true)
			equal(t, v.Check(obj{"t": 1}), false)
		}
		equal(t, compile(t, dangling, reject).Errors(obj{"t": 1}), errs{
			{Path: "/t", Keyword: "$ref", Message: "unresolved reference #/definitions/Missing"},
		})
	})

	t.Run("leave values at their place uncoerced", func(t *testing.T) {
		v := compile(t, dangling, schema.CompileOptions{UnresolvedRefs: "reject", Coerce: true})
		equal(t, v.Parse(obj{"t": "1"}), schema.ParseResult{Errors: errs{
			{Path: "/t", Keyword: "$ref", Message: "unresolved reference #/definitions/Missing"},
		}})
	})

	t.Run("reject a TypeBox Ref without its definition", func(t *testing.T) {
		v := compile(t, fromJSON(t, `{"type":"object","required":["a"],"properties":{"a":{"$ref":"A"}}}`), reject)
		equal(t, v.Errors(obj{"a": obj{"x": "1"}}), errs{{Path: "/a", Keyword: "$ref", Message: "unresolved reference A"}})
	})
}

func TestInlinedChecks(t *testing.T) {
	leaves := []struct {
		schema obj
		values arr
	}{
		{obj{"const": "a"}, arr{"a", "b", 1, nil}},
		{obj{"const": nil}, arr{nil, 0, false, "null"}},
		{obj{"enum": arr{"a", 1, nil}}, arr{"a", 1, nil, "b", 2, true}},
		{obj{"type": arr{"string", "null"}}, arr{"a", nil, 1, obj{}, arr{}}},
		{obj{"type": arr{"integer", "boolean"}}, arr{1, 1.5, true, "1"}},
		{obj{"type": arr{"number", "array"}}, arr{1.5, 2, arr{}, obj{}}},
		{obj{"anyOf": arr{obj{"type": "string"}, obj{"type": "null"}}}, arr{"a", nil, 1}},
		{obj{"anyOf": arr{obj{"type": "integer"}, obj{"type": "string", "minLength": 2}}}, arr{1, 1.5, "ab", "a"}},
		{obj{"type": "integer", "minimum": 1, "exclusiveMaximum": 5}, arr{1, 4, 5, 0, 2.5, "2"}},
		{obj{"type": "number", "exclusiveMinimum": 0, "maximum": 1}, arr{0.5, 1, 0, 1.5, "0.5"}},
		{obj{"type": "integer", "multipleOf": 2}, arr{2, 3, 2.5}},
		{obj{"type": "string", "minLength": 2, "maxLength": 3}, arr{"ab", "abc", "a", "abcd", "😀😀", 12}},
		{obj{"type": "string", "pattern": "^a+$"}, arr{"aa", "ab", 1}},
		{obj{"minimum": 1}, arr{1, 0, "x", nil}},
	}

	t.Run("agree with the standalone check as a property, a pattern property and an item", func(t *testing.T) {
		for _, l := range leaves {
			alone := compile(t, l.schema)
			closed := compile(t, obj{"type": "object", "properties": obj{"p": l.schema}, "additionalProperties": false})
			open := compile(t, obj{"type": "object", "properties": obj{"p": l.schema}, "required": arr{"q"}})
			items := compile(t, obj{"type": "array", "items": l.schema})
			for _, v := range l.values {
				want := alone.Check(v)
				if closed.Check(obj{"p": v}) != want || open.Check(obj{"p": v, "q": 1}) != want || items.Check(arr{v}) != want {
					t.Errorf("%v with %v: not %v everywhere", l.schema, v, want)
				}
			}
		}
	})

	t.Run("find properties in any order", func(t *testing.T) {
		v := compile(t, obj{
			"type":                 "object",
			"properties":           obj{"a": obj{"const": 1}, "b": obj{"type": "string"}, "c": obj{"type": "integer", "minimum": 0}},
			"required":             arr{"a", "c"},
			"additionalProperties": false,
		})
		equal(t, v.Check(obj{"a": 1, "b": "x", "c": 0}), true)
		equal(t, v.Check(obj{"a": 1, "c": 0, "a2": 1}), false)
		equal(t, v.Check(obj{"c": -1, "a": 1}), false)
		equal(t, v.Check(obj{"c": 0, "b": 1, "a": 1}), false)
		equal(t, v.Check(obj{"c": 0, "b": "x"}), false)
	})
}

func TestStringLengths(t *testing.T) {
	t.Run("count a pair as one code point", func(t *testing.T) {
		equal(t, compile(t, obj{"type": "string", "maxLength": 1}).Check("😀"), true)
		equal(t, compile(t, obj{"type": "string", "minLength": 2}).Check("😀"), false)
	})
}

func TestErrorMessages(t *testing.T) {
	t.Run("list at most 20 enum values", func(t *testing.T) {
		values := make(arr, 5000)
		for i := range values {
			values[i] = "v" + itoa(i)
		}
		v := compile(t, obj{"type": "object", "properties": obj{"e": obj{"type": "string", "enum": values}}})
		equal(t, v.Check(obj{"e": "v4999"}), true)
		listed, _ := json.Marshal(values[:20])
		equal(t, v.Errors(obj{"e": "v5000"})[0].Message, "expected one of "+string(listed[:len(listed)-1])+", ... and 4980 more]")
		equal(t, compile(t, obj{"enum": arr{"a", "b"}}).Errors("c"), errs{{Path: "", Keyword: "enum", Message: `expected one of ["a","b"]`}})
	})

	t.Run("accept a 10,000-value enum", func(t *testing.T) {
		values := make(arr, 10000)
		for i := range values {
			values[i] = "member" + itoa(i)
		}
		equal(t, compile(t, obj{"enum": values}).Check("member9999"), true)
	})

	t.Run("describe contains bounds in words", func(t *testing.T) {
		at := func(s obj) string {
			s["type"] = "array"
			return compile(t, s).Errors(arr{"a"})[0].Message
		}
		equal(t, at(obj{"contains": obj{"type": "number"}}), "expected at least 1 matching item")
		equal(t, at(obj{"contains": obj{"type": "number"}, "minContains": 2}), "expected at least 2 matching items")
		equal(t, at(obj{"contains": obj{"type": "string"}, "maxContains": 0, "minContains": 0}), "expected at most 0 matching items")
		equal(t, at(obj{"contains": obj{"type": "number"}, "minContains": 1, "maxContains": 3}), "expected between 1 and 3 matching items")
	})

	t.Run("blame a oneOf failure on the branch that declares most of the object's properties", func(t *testing.T) {
		filter := obj{
			"type":       "object",
			"properties": obj{"where": obj{"$ref": "#/$defs/F"}},
			"$defs": obj{
				"F": obj{
					"oneOf": arr{
						obj{
							"type":                 "object",
							"properties":           obj{"field": obj{"type": "string"}, "eq": obj{"type": "string"}},
							"required":             arr{"field", "eq"},
							"additionalProperties": false,
						},
						obj{
							"type":                 "object",
							"properties":           obj{"and": obj{"type": "array", "items": obj{"$ref": "#/$defs/F"}}},
							"required":             arr{"and"},
							"additionalProperties": false,
						},
					},
				},
			},
		}
		equal(t, compile(t, filter).Errors(obj{"where": obj{"and": arr{obj{"field": "a", "eq": 1, "x": 2}}}}), errs{
			{Path: "/where/and/0/eq", Keyword: "type", Message: "expected string, got integer"},
			{Path: "/where/and/0/x", Keyword: "additionalProperties", Message: "unknown field"},
		})
	})

	t.Run("explain one object reached through the same reference at two paths at each path", func(t *testing.T) {
		s := obj{
			"type":       "object",
			"properties": obj{"a": obj{"$ref": "#/$defs/P"}, "b": obj{"$ref": "#/$defs/P"}},
			"$defs":      obj{"P": obj{"type": "object", "properties": obj{"n": obj{"type": "integer"}}}},
		}
		shared := obj{"n": "x"}
		equal(t, compile(t, s).Errors(obj{"a": shared, "b": shared}), errs{
			{Path: "/a/n", Keyword: "type", Message: "expected integer, got string"},
			{Path: "/b/n", Keyword: "type", Message: "expected integer, got string"},
		})
	})
}

func TestTypeBoxExtraFormats(t *testing.T) {
	formats := schema.CompileOptions{Formats: schema.Formats}
	url := compile(t, obj{"type": "string", "format": "url"}, formats)
	equal(t, url.Check("https://example.com/a?b=1"), true)
	equal(t, url.Check("not a url"), false)
	fragment := compile(t, obj{"type": "string", "format": "json-pointer-uri-fragment"}, formats)
	equal(t, fragment.Check("#/a/b~1c"), true)
	equal(t, fragment.Check("#/a b"), false)
	equal(t, fragment.Check("/a"), false)
}

func TestPatterns(t *testing.T) {
	t.Run("run ECMAScript escapes and fail where RE2 cannot follow", func(t *testing.T) {
		v := compile(t, obj{"type": "string", "pattern": `^[\u4e00-\u9fa5]+\s\d$`})
		equal(t, v.Check("中文 1"), true)
		equal(t, v.Check("abc 1"), false)
		for _, pattern := range []string{`^(?=a)`, `(a)\1`, `(?<!a)b`} {
			if _, err := schema.Compile(obj{"type": "string", "pattern": pattern}, schema.CompileOptions{}); err == nil {
				t.Errorf("%s compiles", pattern)
			}
		}
	})
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
