package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/zero-agentic/automan/harness/schema"
)

// validators are the compiled validators of tool schemas, one per schema,
// by its JSON: tool schemas are long-lived, and a Go map has no identity to
// hold weakly.
var validators sync.Map

func getValidator(parameters map[string]any) (*schema.Validator, error) {
	key, err := Marshal(parameters)
	if err != nil {
		return nil, err
	}
	if v, ok := validators.Load(string(key)); ok {
		return v.(*schema.Validator), nil
	}
	// A $ref that names nothing (a dangling definition in an MCP server's
	// schema) rejects only values at its place, instead of making every call
	// of the tool fail.
	v, err := schema.Compile(parameters, schema.CompileOptions{Formats: schema.Formats, Coerce: true, UnresolvedRefs: "reject"})
	if err != nil {
		return nil, err
	}
	actual, _ := validators.LoadOrStore(string(key), v)
	return actual.(*schema.Validator), nil
}

// formatValidationPath is a schema error path (a JSON Pointer) as the
// dotted path the model sees: /edits/0/oldText is edits.0.oldText.
func formatValidationPath(pointer string) string {
	if pointer == "" {
		return "root"
	}
	segments := strings.Split(pointer[1:], "/")
	for i, s := range segments {
		segments[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return strings.Join(segments, ".")
}

// ValidateToolCall finds the tool a call names and validates the call's
// arguments against its JSON Schema: the validated arguments, or an error
// when the tool is not found or validation fails.
func ValidateToolCall(tools []Tool, call ToolCall) (any, error) {
	for _, t := range tools {
		if t.Name == call.Name {
			return ValidateToolArguments(t, call)
		}
	}
	return nil, errors.New("Tool \"" + call.Name + "\" not found")
}

// ValidateToolArguments validates a call's arguments against the tool's
// JSON Schema. The arguments are coerced first (schema's Parse): models
// often send "42" for a number, a single value for an array, or null for an
// omitted optional property. It returns the validated (and maybe coerced)
// arguments, or an error that lists what failed and the arguments received.
func ValidateToolArguments(tool Tool, call ToolCall) (any, error) {
	if call.ArgumentsError != "" {
		return nil, errors.New("Invalid arguments for tool \"" + call.Name + "\": " + call.ArgumentsError)
	}
	v, err := getValidator(tool.Parameters)
	if err != nil {
		return nil, err
	}
	// A copy, so tools that modify their arguments never modify the tool call
	// in the transcript.
	result := v.Parse(cloneJSON(call.Arguments))
	if result.OK {
		return result.Value, nil
	}
	lines := make([]string, len(result.Errors))
	for i, e := range result.Errors {
		lines[i] = "  - " + formatValidationPath(e.Path) + ": " + e.Message
	}
	var received bytes.Buffer
	enc := json.NewEncoder(&received)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(call.Arguments); err != nil {
		return nil, err
	}
	return nil, errors.New("Validation failed for tool \"" + call.Name + "\":\n" + strings.Join(lines, "\n") +
		"\n\nReceived arguments:\n" + strings.TrimSuffix(received.String(), "\n"))
}

// cloneJSON is a deep copy of a JSON value's objects and arrays.
func cloneJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return x
		}
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = cloneJSON(item)
		}
		return out
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneJSON(item)
		}
		return out
	}
	return v
}
