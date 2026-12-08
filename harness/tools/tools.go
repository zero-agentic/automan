// Package tools holds pi's coding tools as tool definitions: read, write,
// edit, ls, find and grep. Each works on files through its Operations, the
// local file system by default, and resolves paths against the folder it
// is made for (or the extension context's).
package tools

import (
	"encoding/json"
	"errors"

	"github.com/zero-agentic/automan/harness/extensions"
)

// errAborted is the error of a call whose context is done.
var errAborted = errors.New("Operation aborted")

// ToolsOptions are the options of each tool, for the sets below.
type ToolsOptions struct {
	Read  ReadToolOptions
	Write WriteToolOptions
	Edit  EditToolOptions
	Grep  GrepToolOptions
	Find  FindToolOptions
	Ls    LsToolOptions
}

// ToolNames are the tools' names.
var ToolNames = []string{"read", "edit", "write", "grep", "find", "ls"}

// NewToolDefinition is the tool called name, or false for no such tool.
func NewToolDefinition(name, cwd string, o ToolsOptions) (extensions.ToolDefinition, bool) {
	switch name {
	case "read":
		return NewReadToolDefinition(cwd, o.Read), true
	case "edit":
		return NewEditToolDefinition(cwd, o.Edit), true
	case "write":
		return NewWriteToolDefinition(cwd, o.Write), true
	case "grep":
		return NewGrepToolDefinition(cwd, o.Grep), true
	case "find":
		return NewFindToolDefinition(cwd, o.Find), true
	case "ls":
		return NewLsToolDefinition(cwd, o.Ls), true
	}
	return extensions.ToolDefinition{}, false
}

// NewCodingToolDefinitions are read, edit and write: pi's coding set,
// which has no bash here.
func NewCodingToolDefinitions(cwd string, o ToolsOptions) []extensions.ToolDefinition {
	return []extensions.ToolDefinition{NewReadToolDefinition(cwd, o.Read), NewEditToolDefinition(cwd, o.Edit), NewWriteToolDefinition(cwd, o.Write)}
}

// NewReadOnlyToolDefinitions are read, grep, find and ls.
func NewReadOnlyToolDefinitions(cwd string, o ToolsOptions) []extensions.ToolDefinition {
	return []extensions.ToolDefinition{NewReadToolDefinition(cwd, o.Read), NewGrepToolDefinition(cwd, o.Grep), NewFindToolDefinition(cwd, o.Find), NewLsToolDefinition(cwd, o.Ls)}
}

// NewAllToolDefinitions are every tool, by name.
func NewAllToolDefinitions(cwd string, o ToolsOptions) map[string]extensions.ToolDefinition {
	m := map[string]extensions.ToolDefinition{}
	for _, name := range ToolNames {
		m[name], _ = NewToolDefinition(name, cwd, o)
	}
	return m
}

// cwdOf is the extension context's folder, or cwd without one.
func cwdOf(ec extensions.Context, cwd string) string {
	if ec != nil && ec.Cwd() != "" {
		return ec.Cwd()
	}
	return cwd
}

// readOnly are the annotations of a tool that changes nothing.
func readOnly() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(true)}
}

// destructive are the annotations of a tool that may overwrite files.
func destructive() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(false), DestructiveHint: new(true)}
}

// preferJSONSchema asks the provider to keep arguments to the schema when
// it can.
var preferJSONSchema = &extensions.ConstrainedSamplingConfig{Type: "json_schema", Strict: "prefer"}

// stringParam is params[key] when it is a string.
func stringParam(params map[string]any, key string) (string, bool) {
	s, ok := params[key].(string)
	return s, ok
}

// numberParam is params[key] when it is a number.
func numberParam(params map[string]any, key string) (float64, bool) {
	switch v := params[key].(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

// boolParam is params[key] when it is true.
func boolParam(params map[string]any, key string) bool {
	b, _ := params[key].(bool)
	return b
}
