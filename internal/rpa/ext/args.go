// Shared schema, argument, and result helpers of the RPA tools.

package ext

import (
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
)

var (
	flowProp    = stringProp("Flow ID (filename stem under ~/.automan/rpa/).")
	yamlProp    = stringProp("Full flow YAML (version: 1, name, steps, optional guards, popups, preflight, teardown).")
	datasetProp = stringProp("The dataset, by its id or its name.")
)

func objectSchema(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		var req []any
		for _, r := range required {
			req = append(req, r)
		}
		s["required"] = req
	}
	return s
}

func stringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func readOnlyHints() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(true)}
}

func notDestructiveHints() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(false), DestructiveHint: new(false)}
}

// fail is a tool's error result, in the form the operators' tools use.
func fail(code, message string) agent.AgentToolResult {
	r := agent.TextResult("error: " + code + "\n" + message)
	r.IsError = true
	return r
}

func argString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

// argInt is a number argument, def when it is not there.
func argInt(m map[string]any, key string, def int) int {
	switch n := m[key].(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return def
}

// oneLine joins s into one line of at most 120 characters.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}

// cut shortens s to n characters, ending with … when it cut.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
