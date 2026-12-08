package schema_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/schema"
)

// Compile with Coerce: Coerce and Parse, the three coercion passes
// (optional nulls, TypeBox's conversion rules, primitive coercion by type),
// their order where they conflict, and the guarantees around them.

var coercing = schema.CompileOptions{Formats: schema.Formats, Coerce: true}

func coerce(t *testing.T, s any, value any) any {
	t.Helper()
	return compile(t, s, coercing).Coerce(value)
}

// coerceValue is the coerced value property of {value} under an object
// schema with one required property value.
func coerceValue(t *testing.T, s any, value any) any {
	t.Helper()
	root := obj{"type": "object", "properties": obj{"value": s}, "required": arr{"value"}}
	return coerce(t, root, obj{"value": value}).(obj)["value"]
}

func ok(value any) schema.ParseResult { return schema.ParseResult{OK: true, Value: value} }

func sameMap(a, b obj) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

var (
	num  = schema.Num
	str  = schema.Str
	int_ = schema.Int
	opt  = schema.Opt
	sobj = schema.Obj
	sarr = schema.Arr
)

func TestCompileCoerceOption(t *testing.T) {
	t.Run("adds Coerce only with Coerce", func(t *testing.T) {
		plain := compile(t, sobj(schema.Properties{"n": num()}))
		defer func() {
			if r := recover(); r == nil || !strings.Contains(r.(string), "Coerce") {
				t.Errorf("recover() = %v", r)
			}
		}()
		plain.Coerce(obj{"n": "1"})
	})
}

func TestCoerce(t *testing.T) {
	t.Run("never modifies the value", func(t *testing.T) {
		value := obj{"count": "42", "tags": "a"}
		equal(t, coerce(t, sobj(schema.Properties{"count": num(), "tags": sarr(str())}), value), obj{"count": 42.0, "tags": arr{"a"}})
		equal(t, value, obj{"count": "42", "tags": "a"})
	})

	t.Run("returns the value itself when nothing changes", func(t *testing.T) {
		value := obj{"a": obj{"b": arr{1, 2}}, "c": "x"}
		s := sobj(schema.Properties{"a": sobj(schema.Properties{"b": sarr(num())}), "c": str()})
		if !sameMap(coerce(t, s, value).(obj), value) {
			t.Error("copied an unchanged value")
		}
	})

	t.Run("copies only the changed paths", func(t *testing.T) {
		unchanged := obj{"b": arr{1, 2}}
		value := obj{"a": unchanged, "c": obj{"d": "1"}}
		s := sobj(schema.Properties{"a": sobj(schema.Properties{"b": sarr(num())}), "c": sobj(schema.Properties{"d": num()})})
		coerced := coerce(t, s, value).(obj)
		equal(t, coerced, obj{"a": obj{"b": arr{1, 2}}, "c": obj{"d": 1.0}})
		if sameMap(coerced, value) || !sameMap(coerced["a"].(obj), unchanged) {
			t.Error("copied the wrong paths")
		}
		equal(t, value["c"], obj{"d": "1"})
	})

	t.Run("leaves values it cannot coerce for the check to report", func(t *testing.T) {
		v := compile(t, sobj(schema.Properties{"count": num()}), coercing)
		coerced := v.Coerce(obj{"count": "many"})
		equal(t, coerced, obj{"count": "many"})
		equal(t, v.Check(coerced), false)
	})
}

func TestParse(t *testing.T) {
	t.Run("returns the coerced value when it is valid", func(t *testing.T) {
		v := compile(t, sobj(schema.Properties{"count": num(), "tags": sarr(str())}), coercing)
		equal(t, v.Parse(obj{"count": "42", "tags": "a"}), ok(obj{"count": 42.0, "tags": arr{"a"}}))
	})

	t.Run("returns the errors of the coerced value when it is invalid", func(t *testing.T) {
		v := compile(t, sobj(schema.Properties{"count": num(), "name": str()}), coercing)
		equal(t, v.Parse(obj{"count": "many", "name": 7}), schema.ParseResult{Errors: errs{
			{Path: "/count", Keyword: "type", Message: "expected number, got string"},
		}})
	})
}

func TestValidate(t *testing.T) {
	t.Run("checks without coercing, with or without the coerce option", func(t *testing.T) {
		s := sobj(schema.Properties{"count": num(), "tags": sarr(str())})
		value := obj{"count": 42, "tags": arr{"a"}}
		for _, v := range []*schema.Validator{compile(t, s), compile(t, s, coercing)} {
			result := v.Validate(value)
			if !result.OK || !sameMap(result.Value.(obj), value) {
				t.Errorf("Validate = %v", result)
			}
			// Parse would turn "42" into 42 and "a" into ["a"]; Validate reports
			// both.
			equal(t, v.Validate(obj{"count": "42", "tags": "a"}), schema.ParseResult{Errors: errs{
				{Path: "/count", Keyword: "type", Message: "expected number, got string"},
				{Path: "/tags", Keyword: "type", Message: "expected array, got string"},
			}})
		}
	})
}

func TestOptionalNulls(t *testing.T) {
	t.Run("drops null in optional non-nullable properties, also nested", func(t *testing.T) {
		s := sobj(schema.Properties{
			"path":     str(),
			"offset":   opt(num()),
			"nullable": opt(schema.Nullable(str())),
			"metadata": sobj(schema.Properties{"enabled": opt(obj{"type": "boolean"})}),
		}, obj{"open": true})
		equal(t, coerce(t, s, obj{"path": "file.txt", "offset": nil, "nullable": nil, "metadata": obj{"enabled": nil}}), obj{
			"path":     "file.txt",
			"nullable": nil,
			"metadata": obj{},
		})
	})

	t.Run("keeps a null whose property is a $ref (the reference may allow it)", func(t *testing.T) {
		s := obj{
			"type":       "object",
			"properties": obj{"value": obj{"$ref": "#/$defs/value"}},
			"$defs":      obj{"value": obj{"anyOf": arr{obj{"type": "number"}, obj{"type": "null"}}}},
		}
		equal(t, coerce(t, s, obj{"value": nil}), obj{"value": nil})
	})

	t.Run("walks array items", func(t *testing.T) {
		s := obj{"type": "array", "items": sobj(schema.Properties{"a": str(), "b": opt(int_())})}
		equal(t, coerce(t, s, arr{obj{"a": "x", "b": nil}}), arr{obj{"a": "x"}})
	})
}

func TestConversionRules(t *testing.T) {
	t.Run("converts primitives by type", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": "number"}, "42"), 42.0)
		equal(t, coerceValue(t, obj{"type": "number"}, ""), 0.0)
		equal(t, coerceValue(t, obj{"type": "number"}, "true"), 1.0)
		equal(t, coerceValue(t, obj{"type": "integer"}, "3.5"), 3.0)
		equal(t, coerceValue(t, obj{"type": "integer"}, 1.5), 1.0)
		equal(t, coerceValue(t, obj{"type": "boolean"}, "1"), true)
		equal(t, coerceValue(t, obj{"type": "boolean"}, "FALSE"), false)
		equal(t, coerceValue(t, obj{"type": "null"}, "null"), nil)
		equal(t, coerceValue(t, obj{"type": "string"}, 42), "42")
	})

	t.Run("wraps a single value into an array and converts the items", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": "array", "items": obj{"type": "number"}}, "1"), arr{1.0})
		equal(t, coerceValue(t, obj{"type": "array", "items": obj{"type": "string"}}, nil), arr{"null"})
	})

	t.Run("converts tuple items in place and never wraps for a tuple", func(t *testing.T) {
		tuple := obj{"type": "array", "prefixItems": arr{obj{"type": "number"}, obj{"type": "boolean"}}, "items": false}
		equal(t, coerceValue(t, tuple, arr{"1", "true"}), arr{1.0, true})
		equal(t, coerceValue(t, tuple, "1"), "1")
	})

	t.Run("converts const and enum values only when the result is a member", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"const": 1}, "1"), 1.0)
		equal(t, coerceValue(t, obj{"const": 1}, "2"), "2")
		equal(t, coerceValue(t, obj{"enum": arr{1, 2, "hello"}}, "2"), 2.0)
		equal(t, coerceValue(t, obj{"enum": arr{1, 2, "hello"}}, "world"), "world")
	})

	t.Run("keeps a value one union branch accepts, else takes the first branch whose conversion the union accepts", func(t *testing.T) {
		union := obj{"anyOf": arr{obj{"type": "number"}, obj{"type": "null"}}}
		equal(t, coerceValue(t, union, nil), nil)
		equal(t, coerceValue(t, union, "42"), 42.0)
		equal(t, coerceValue(t, union, "null"), nil)
		equal(t, coerceValue(t, obj{"oneOf": arr{obj{"type": "boolean"}, obj{"type": "number"}}}, "1"), true)
	})

	t.Run("converts allOf with each member in turn", func(t *testing.T) {
		open := obj{"open": true}
		s := obj{"allOf": arr{sobj(schema.Properties{"a": num()}, open), sobj(schema.Properties{"b": obj{"type": "boolean"}}, open)}}
		equal(t, coerce(t, s, obj{"a": "1", "b": "true"}), obj{"a": 1.0, "b": true})
	})

	t.Run("follows $ref", func(t *testing.T) {
		s := obj{
			"type":       "object",
			"properties": obj{"item": obj{"$ref": "#/$defs/item"}},
			"$defs":      obj{"item": obj{"type": "object", "properties": obj{"id": obj{"type": "integer"}}}},
		}
		equal(t, coerce(t, s, obj{"item": obj{"id": "7"}}), obj{"item": obj{"id": 7.0}})
	})

	t.Run("follows a relative $ref from the root $id on the first call of a schema with $dynamicRef", func(t *testing.T) {
		s := obj{
			"$id":            "https://example.com/root.json",
			"$dynamicAnchor": "node",
			"type":           "object",
			"properties":     obj{"count": obj{"$ref": "defs/n.json"}, "children": obj{"type": "array", "items": obj{"$dynamicRef": "#node"}}},
		}
		options := schema.CompileOptions{Coerce: true, Schemas: map[string]any{"https://example.com/defs/n.json": obj{"type": "integer"}}}
		equal(t, compile(t, s, options).Coerce(obj{"count": "2"}), obj{"count": 2.0})
		v := compile(t, s, options)
		equal(t, v.Parse(obj{"count": "2"}), ok(obj{"count": 2.0}))
		equal(t, v.Parse(obj{"count": "2"}), ok(obj{"count": 2.0}))
	})

	t.Run("converts patternProperties and additionalProperties", func(t *testing.T) {
		s := obj{
			"type":                 "object",
			"properties":           obj{"a": obj{"type": "number"}},
			"patternProperties":    obj{"^n_": obj{"type": "number"}},
			"additionalProperties": obj{"type": "boolean"},
		}
		equal(t, coerce(t, s, obj{"a": "1", "n_x": "2", "other": "true"}), obj{"a": 1.0, "n_x": 2.0, "other": true})
	})
}

func TestPrimitiveCoercion(t *testing.T) {
	t.Run("coerces like Ajv's coerceTypes", func(t *testing.T) {
		cases := []struct{ schema, input, want any }{
			{obj{"type": "number"}, true, 1.0},
			{obj{"type": "number"}, nil, 0.0},
			{obj{"type": "integer"}, "42", 42.0},
			{obj{"type": "boolean"}, "true", true},
			{obj{"type": "boolean"}, 0, false},
			{obj{"type": "string"}, true, "true"},
			{obj{"type": "null"}, "", nil},
			{obj{"type": "null"}, 0, nil},
			{obj{"type": "null"}, false, nil},
		}
		for _, c := range cases {
			equal(t, coerceValue(t, c.schema, c.input), c.want)
		}
	})

	t.Run("leaves a value that matches one of a type array's types, else takes the first coercible type", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": arr{"number", "string"}}, "1"), "1")
		equal(t, coerceValue(t, obj{"type": arr{"boolean", "number"}}, "1"), 1.0)
		equal(t, coerceValue(t, obj{"type": arr{"integer", "null"}}, "5"), 5.0)
	})

	t.Run("accepts null for nullable array schemas with items", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": arr{"array", "null"}, "items": obj{"type": "string"}}, nil), nil)
	})

	t.Run("coerces nullable unions when the value matches no branch", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"anyOf": arr{obj{"type": "number"}, obj{"type": "null"}}}, "42"), 42.0)
		equal(t, coerceValue(t, obj{"oneOf": arr{obj{"type": "number"}, obj{"type": "null"}}}, nil), nil)
	})

	t.Run("leaves values no rule coerces", func(t *testing.T) {
		v := compile(t, obj{"type": "object", "properties": obj{"value": obj{"type": "integer"}}, "required": arr{"value"}}, coercing)
		for _, input := range []any{"abc", "4x", obj{}, arr{"1", "2"}} {
			if v.Check(v.Coerce(obj{"value": input})) {
				t.Errorf("%v coerced into a valid value", input)
			}
		}
	})
}

func TestConversionRulesWin(t *testing.T) {
	t.Run("turns null into 'null' for a required string (pass 3 alone would give '')", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": "string"}, nil), "null")
	})

	t.Run("turns '' into 0 for a number (pass 3 leaves an empty string)", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": "number"}, ""), 0.0)
	})

	t.Run("turns '1' and '0' into booleans (pass 3 takes only 'true', 'false', 1 and 0)", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": "boolean"}, "0"), false)
	})

	t.Run("truncates '42.1' for an integer (pass 3 rejects it)", func(t *testing.T) {
		equal(t, coerceValue(t, obj{"type": "integer"}, "42.1"), 42.0)
	})

	t.Run("drops an optional null before converting it (pass 2 alone would give 'null')", func(t *testing.T) {
		equal(t, coerce(t, sobj(schema.Properties{"name": opt(str())}), obj{"name": nil}), obj{})
	})
}

func TestRecursiveCoercion(t *testing.T) {
	tree := obj{
		"type":       "object",
		"properties": obj{"t": obj{"$ref": "#/$defs/Tree"}},
		"$defs":      obj{"Tree": obj{"anyOf": arr{obj{"type": "string"}, obj{"type": "array", "items": obj{"$ref": "#/$defs/Tree"}}}}},
	}
	jsonSchema := obj{
		"type":       "object",
		"properties": obj{"data": obj{"$ref": "#/$defs/Json"}},
		"required":   arr{"data"},
		"$defs": obj{
			"Json": obj{
				"anyOf": arr{
					obj{"type": "string"},
					obj{"type": "number"},
					obj{"type": "boolean"},
					obj{"type": "array", "items": obj{"$ref": "#/$defs/Json"}},
					obj{"type": "object", "additionalProperties": obj{"$ref": "#/$defs/Json"}},
				},
			},
		},
	}

	t.Run("convert through a recursive union by its first accepting branch", func(t *testing.T) {
		v := compile(t, tree, coercing)
		equal(t, v.Parse(obj{"t": arr{"a", arr{"b"}}}), ok(obj{"t": arr{"a", arr{"b"}}}))
		equal(t, v.Parse(obj{"t": 5}), ok(obj{"t": "5"}))
		equal(t, v.Parse(obj{"t": arr{5}}), ok(obj{"t": arr{"5"}}))
		equal(t, compile(t, jsonSchema, coercing).Parse(obj{"data": obj{"a": arr{1, nil}}}), ok(obj{"data": obj{"a": arr{1, "null"}}}))
	})

	t.Run("leave a value a recursive schema cannot convert as it is, for the check to report", func(t *testing.T) {
		v := compile(t, tree, coercing)
		equal(t, v.Parse(obj{"t": obj{}}).OK, false)
		equal(t, v.Coerce(obj{"t": obj{"a": 1}}), obj{"t": obj{"a": 1}})
	})

	t.Run("convert a scalar-or-array schema that refers to itself", func(t *testing.T) {
		s := obj{
			"type": "object",
			"properties": obj{
				"value": obj{"anyOf": arr{obj{"type": "number"}, obj{"type": "array", "items": obj{"$ref": "#/properties/value"}}}},
			},
			"required": arr{"value"},
		}
		v := compile(t, s, coercing)
		equal(t, v.Parse(obj{"value": "42"}), ok(obj{"value": 42.0}))
		equal(t, v.Parse(obj{"value": arr{"1", arr{"2"}}}), ok(obj{"value": arr{1.0, arr{2.0}}}))
		equal(t, v.Parse(obj{"value": obj{}}).OK, false)
	})

	t.Run("stop at a schema that cycles through shared objects instead of $ref", func(t *testing.T) {
		node := obj{"anyOf": arr{obj{"type": "number"}}}
		node["anyOf"] = append(node["anyOf"].(arr), obj{"type": "array", "items": node})
		v := compile(t, node, coercing)
		equal(t, v.Parse("42"), ok(42.0))
		equal(t, v.Parse(arr{"1", arr{"2"}}), ok(arr{1.0, arr{2.0}}))
		equal(t, v.Parse(obj{}).OK, false)
	})

	t.Run("reset the re-entry state between calls and leave the input unchanged", func(t *testing.T) {
		v := compile(t, obj{"anyOf": arr{obj{"type": "number"}, obj{"type": "array", "items": obj{"$ref": "#"}}}}, coercing)
		for range 20 {
			equal(t, v.Parse(obj{}).OK, false)
			equal(t, v.Parse("42"), ok(42.0))
			input := arr{1, "2", arr{"3"}}
			equal(t, v.Parse(input), ok(arr{1, 2.0, arr{3.0}}))
			equal(t, input, arr{1, "2", arr{"3"}})
		}
	})

	t.Run("convert and explain a deep value that every branch of a recursive union rejects, in linear time", func(t *testing.T) {
		// Each object branch converts and explains every child: without
		// memoizing per call this is 2^depth work.
		S := obj{
			"anyOf": arr{
				obj{"type": "object", "additionalProperties": obj{"$ref": "#/$defs/S"}, "required": arr{"a"}},
				obj{"type": "object", "additionalProperties": obj{"$ref": "#/$defs/S"}, "required": arr{"b"}},
			},
		}
		v := compile(t, obj{"type": "object", "properties": obj{"s": obj{"$ref": "#/$defs/S"}}, "$defs": obj{"S": S}}, coercing)
		var value any = obj{"x": 1}
		for range 40 {
			value = obj{"c": value}
		}
		var want errs
		for i := range 41 {
			want = append(want, schema.ValidationError{Path: "/s" + strings.Repeat("/c", i) + "/a", Keyword: "required", Message: "missing"})
		}
		want = append(want, schema.ValidationError{Path: "/s" + strings.Repeat("/c", 40) + "/x", Keyword: "type", Message: "expected object, got integer"})
		equal(t, v.Parse(obj{"s": value}), schema.ParseResult{Errors: want})
	})

	t.Run("convert a TypeBox Cyclic union", func(t *testing.T) {
		cyclic := fromJSON(t, `{"type":"object","required":["t"],"properties":{"t":{"$defs":{"Tree":{"anyOf":[{"type":"string"},{"type":"array","items":{"$ref":"Tree"}}],"$id":"Tree"}},"$ref":"Tree"}}}`)
		v := compile(t, cyclic, coercing)
		equal(t, v.Parse(obj{"t": arr{5}}), ok(obj{"t": arr{"5"}}))
		equal(t, v.Parse(obj{"t": obj{"a": 1}}).OK, false)
	})
}

func TestMemberKeywords(t *testing.T) {
	t.Run("keep a pattern-matched property from additionalProperties in every pass", func(t *testing.T) {
		record := fromJSON(t, `{"type":"object","patternProperties":{"^.*$":{"type":"number"}},"additionalProperties":{"type":"string"}}`)
		equal(t, compile(t, record, coercing).Parse(obj{"n1": "1"}), ok(obj{"n1": 1.0}))
		plain := obj{
			"type":                 "object",
			"patternProperties":    obj{"^n_": obj{"type": arr{"integer", "null"}}},
			"additionalProperties": obj{"type": "string"},
		}
		equal(t, coerce(t, plain, obj{"n_a": "5", "other": 7}), obj{"n_a": 5.0, "other": "7"})
	})

	t.Run("drop optional nulls inside declared, pattern and additional property values alike", func(t *testing.T) {
		item := sobj(schema.Properties{"n": opt(int_(obj{"minimum": 1}))})
		schemas := []obj{
			sobj(schema.Properties{"entry": item}),
			schema.Map(item),
			{"type": "object", "patternProperties": obj{"^entry$": item}, "additionalProperties": false},
		}
		for _, s := range schemas {
			input := obj{"entry": obj{"n": nil}}
			equal(t, compile(t, s, coercing).Parse(input), ok(obj{"entry": obj{}}))
			equal(t, input, obj{"entry": obj{"n": nil}})
		}
	})

	t.Run("keep a null under pattern and additional properties: their keys are not optional properties", func(t *testing.T) {
		s := obj{"type": "object", "additionalProperties": obj{"type": arr{"integer", "null"}}}
		equal(t, compile(t, s, coercing).Parse(obj{"n": nil}), ok(obj{"n": nil}))
	})

	t.Run("drop optional nulls in tuple items as in array items", func(t *testing.T) {
		item := sobj(schema.Properties{"n": opt(int_())})
		equal(t, compile(t, sarr(item), coercing).Coerce(arr{obj{"n": nil}}), arr{obj{}})
		equal(t, compile(t, schema.Tuple([]schema.Schema{item}), coercing).Coerce(arr{obj{"n": nil}}), arr{obj{}})
	})

	t.Run("coerce tuple items by type in pass 3", func(t *testing.T) {
		s := obj{"type": "array", "prefixItems": arr{obj{"type": arr{"integer", "null"}}, obj{"type": arr{"boolean", "null"}}}}
		equal(t, coerce(t, s, arr{"5", "true"}), arr{5.0, true})
	})

	t.Run("convert the properties a union node declares besides its branches", func(t *testing.T) {
		s := obj{
			"type":       "object",
			"properties": obj{"a": obj{"type": "integer"}, "b": obj{"type": "integer"}},
			"anyOf":      arr{obj{"required": arr{"a"}}, obj{"required": arr{"b"}}},
		}
		equal(t, compile(t, s, coercing).Parse(obj{"a": "3.5"}), ok(obj{"a": 3.0}))
	})

	for _, keyword := range []string{"anyOf", "oneOf"} {
		t.Run("check "+keyword+" candidates after the node's own properties convert", func(t *testing.T) {
			s := obj{
				"type": "object",
				keyword: arr{
					obj{"type": "object", "properties": obj{"a": obj{"type": "array", "items": obj{"type": "integer"}}}, "required": arr{"a"}},
					obj{"type": "object", "properties": obj{"b": obj{"type": "boolean"}}, "required": arr{"b"}},
				},
				"properties": obj{"c": obj{"type": "integer"}},
				"required":   arr{"c"},
			}
			input := obj{"a": "3", "c": "2"}
			equal(t, compile(t, s, coercing).Parse(input), ok(obj{"a": arr{3.0}, "c": 2.0}))
			equal(t, input, obj{"a": "3", "c": "2"})
		})
	}
}
