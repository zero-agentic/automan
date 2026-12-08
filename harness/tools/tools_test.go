package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/golden"
)

// TestToolTexts pins what the model reads of each tool, and its
// annotations.
func TestToolTexts(t *testing.T) {
	type tool struct {
		Name             string         `json:"name"`
		Label            string         `json:"label"`
		Description      string         `json:"description"`
		PromptSnippet    string         `json:"promptSnippet"`
		PromptGuidelines []string       `json:"promptGuidelines,omitempty"`
		ReadOnly         *bool          `json:"readOnlyHint,omitempty"`
		Destructive      *bool          `json:"destructiveHint,omitempty"`
		Parameters       map[string]any `json:"parameters"`
		OutputSchema     map[string]any `json:"outputSchema,omitempty"`
		Strict           string         `json:"constrainedSampling,omitempty"`
		Prepares         bool           `json:"prepareArguments,omitempty"`
	}
	var tools []tool
	for _, name := range ToolNames {
		d, _ := NewToolDefinition(name, "/", ToolsOptions{})
		tl := tool{d.Name, d.Label, d.Description, d.PromptSnippet, d.PromptGuidelines, d.Annotations.ReadOnlyHint, d.Annotations.DestructiveHint,
			d.Parameters, d.OutputSchema, "", d.PrepareArguments != nil}
		if c := d.ConstrainedSampling; c != nil {
			tl.Strict = c.Type + " " + c.Strict
		}
		tools = append(tools, tl)
	}
	data, err := json.MarshalIndent(tools, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden.Compare(t, "testdata/tools.json", string(data)+"\n")
}

func TestToolSets(t *testing.T) {
	names := func(ns []string) string { return strings.Join(ns, " ") }
	var coding, readOnly []string
	for _, d := range NewCodingToolDefinitions("/", ToolsOptions{}) {
		coding = append(coding, d.Name)
	}
	for _, d := range NewReadOnlyToolDefinitions("/", ToolsOptions{}) {
		readOnly = append(readOnly, d.Name)
		if d.Annotations.ReadOnlyHint == nil || !*d.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", d.Name)
		}
	}
	if names(coding) != "read edit write" || names(readOnly) != "read grep find ls" || len(NewAllToolDefinitions("/", ToolsOptions{})) != 6 {
		t.Errorf("sets: %s; %s", names(coding), names(readOnly))
	}
	if _, ok := NewToolDefinition("bash", "/", ToolsOptions{}); ok {
		t.Error("bash")
	}
}
