package ai

import (
	"reflect"
	"strings"
	"testing"
)

type object = map[string]any

func echoCall(s any, value any) (Tool, ToolCall) {
	tool := Tool{
		Name:        "echo",
		Description: "Echo tool",
		Parameters:  object{"type": "object", "properties": object{"value": s}, "required": []any{"value"}},
	}
	return tool, ToolCall{ID: "tool-1", Name: "echo", Arguments: object{"value": value}}
}

func validated(t *testing.T, tool Tool, call ToolCall, want any) {
	t.Helper()
	got, err := ValidateToolArguments(tool, call)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func rejected(t *testing.T, tool Tool, call ToolCall, want string) {
	t.Helper()
	_, err := ValidateToolArguments(tool, call)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestValidateToolArguments(t *testing.T) {
	t.Run("coerces serialized plain JSON schemas like TypeBox schemas", func(t *testing.T) {
		cases := []struct{ schema, input, want any }{
			{object{"type": "number"}, "42", 42.0},
			{object{"type": "number"}, true, 1.0},
			{object{"type": "number"}, nil, 0.0},
			{object{"type": "integer"}, "42", 42.0},
			{object{"type": "boolean"}, "true", true},
			{object{"type": "boolean"}, "false", false},
			{object{"type": "boolean"}, 1.0, true},
			{object{"type": "boolean"}, 0.0, false},
			// TypeBox's conversion rules come first: null is "null" for a
			// required string.
			{object{"type": "string"}, nil, "null"},
			{object{"type": "string"}, true, "true"},
			{object{"type": "null"}, "", nil},
			{object{"type": "null"}, 0.0, nil},
			{object{"type": "null"}, false, nil},
			{object{"type": []any{"number", "string"}}, "1", "1"},
			{object{"type": []any{"boolean", "number"}}, "1", 1.0},
			{object{"type": "boolean"}, "1", true},
			{object{"type": "boolean"}, "0", false},
			{object{"type": "null"}, "null", nil},
			{object{"type": "integer"}, "42.1", 42.0},
			{object{"type": "array", "items": object{"type": "number"}}, "7", []any{7.0}},
		}
		for _, c := range cases {
			tool, call := echoCall(c.schema, c.input)
			validated(t, tool, call, object{"value": c.want})
		}
	})

	t.Run("treats null as omission for optional non-nullable properties", func(t *testing.T) {
		tool := Tool{Name: "echo", Parameters: object{
			"type": "object",
			"properties": object{
				"path":     object{"type": "string"},
				"offset":   object{"type": "number"},
				"nullable": object{"anyOf": []any{object{"type": "string"}, object{"type": "null"}}},
				"metadata": object{"type": "object", "properties": object{"enabled": object{"type": "boolean"}}},
			},
			"required": []any{"path", "metadata"},
		}}
		call := ToolCall{Name: "echo", Arguments: object{"path": "file.txt", "offset": nil, "nullable": nil, "metadata": object{"enabled": nil}}}
		validated(t, tool, call, object{"path": "file.txt", "nullable": nil, "metadata": object{}})
	})

	t.Run("preserves optional nulls whose referenced schema is nullable", func(t *testing.T) {
		tool := Tool{Name: "echo", Parameters: object{
			"type":       "object",
			"properties": object{"value": object{"$ref": "#/$defs/value"}},
			"$defs":      object{"value": object{"anyOf": []any{object{"type": "number"}, object{"type": "null"}}}},
		}}
		validated(t, tool, ToolCall{Name: "echo", Arguments: object{"value": nil}}, object{"value": nil})
	})

	t.Run("preserves a value that already matches a nullable union arm", func(t *testing.T) {
		for _, keyword := range []string{"anyOf", "oneOf"} {
			tool, call := echoCall(object{keyword: []any{object{"type": "number"}, object{"type": "null"}}}, nil)
			validated(t, tool, call, object{"value": nil})
		}
	})

	t.Run("still coerces nullable unions when the original value does not match any arm", func(t *testing.T) {
		tool, call := echoCall(object{"anyOf": []any{object{"type": "number"}, object{"type": "null"}}}, "42")
		validated(t, tool, call, object{"value": 42.0})
	})

	t.Run("accepts null for nullable array schemas with items", func(t *testing.T) {
		tool, call := echoCall(object{"type": []any{"array", "null"}, "items": object{"type": "string"}}, nil)
		validated(t, tool, call, object{"value": nil})
	})

	t.Run("rejects invalid coercions for serialized plain JSON schemas", func(t *testing.T) {
		cases := []struct{ schema, input any }{
			{object{"type": "boolean"}, "yes"},
			{object{"type": "number"}, "abc"},
			{object{"type": "null"}, "nil"},
			{object{"type": "integer"}, "4x"},
		}
		for _, c := range cases {
			tool, call := echoCall(c.schema, c.input)
			rejected(t, tool, call, "Validation failed")
		}
	})

	t.Run("lists pi-schema's errors, then the arguments it received", func(t *testing.T) {
		tool, call := echoCall(object{"type": "number"}, "many")
		_, err := ValidateToolArguments(tool, call)
		want := "Validation failed for tool \"echo\":\n  - value: expected number, got string\n\nReceived arguments:\n{\n  \"value\": \"many\"\n}"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("reports a missing required property at the property", func(t *testing.T) {
		tool, call := echoCall(object{"type": "string"}, "x")
		call.Arguments = object{}
		rejected(t, tool, call, "  - value: missing")
	})

	t.Run("returns a copy of the arguments, also when nothing is coerced", func(t *testing.T) {
		tool, call := echoCall(object{"type": "string"}, "x")
		args, err := ValidateToolArguments(tool, call)
		if err != nil {
			t.Fatal(err)
		}
		args.(object)["value"] = "y"
		if call.Arguments["value"] != "x" {
			t.Error("the arguments are the call's own")
		}
	})

	t.Run("reports malformed arguments JSON instead of validating empty arguments", func(t *testing.T) {
		tool := Tool{Name: "echo", Parameters: object{"type": "object", "properties": object{"value": object{"type": "string"}}}}
		call := ToolCall{Name: "echo", Arguments: object{}, ArgumentsError: "Unexpected token"}
		rejected(t, tool, call, `Invalid arguments for tool "echo": Unexpected token`)
	})
}

func TestValidateToolCall(t *testing.T) {
	tool, call := echoCall(object{"type": "number"}, "1")
	if _, err := ValidateToolCall([]Tool{tool}, ToolCall{Name: "other"}); err == nil || err.Error() != `Tool "other" not found` {
		t.Errorf("err = %v", err)
	}
	args, err := ValidateToolCall([]Tool{tool}, call)
	if err != nil || !reflect.DeepEqual(args, object{"value": 1.0}) {
		t.Errorf("args = %v, err = %v", args, err)
	}
}
