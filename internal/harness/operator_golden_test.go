package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/golden"
)

// TestRecordedOperator records what the built-in operator is given: the
// system prompt and the tools, which TestRecordedRunner leaves out. One
// scripted task, one request, for each of the variants the prompt and the
// tools depend on.
//
// A file holds the system prompt as the model reads it, the tools' names
// in request order, and the name, description and schema of each tool the
// harness writes itself (remember, finish, later skill), in that order. A
// tool or a section of the prompt that is added later is a pure insertion
// in the diff. The MCP server's tools are named only: their descriptions
// change with internal/mcp, not with the harness.
func TestRecordedOperator(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		recordOperator(t, "default", func(h *harness) error {
			return h.r.Start(Config{}, "pixel", "Open Calculator")
		})
	})
	t.Run("no-memory", func(t *testing.T) {
		recordOperator(t, "no-memory", func(h *harness) error {
			return h.r.Start(Config{NoMemory: true}, "pixel", "Open Calculator")
		})
	})
	t.Run("scheduled", func(t *testing.T) {
		recordOperator(t, "scheduled", func(h *harness) error {
			return h.r.StartScheduled(Config{}, "pixel", "Check the weather",
				Scheduled{Unattended: true, Condition: "it will rain", Zone: time.UTC})
		})
	})
}

func recordOperator(t *testing.T, variant string, start func(*harness) error) {
	h := newHarness(t)
	mem, err := OpenMemories("")
	if err != nil {
		t.Fatal(err)
	}
	h.r.opt.Memories = mem
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 1000, use("t1", finishName, map[string]any{
				"outcome": "done", "summary": "Done.", conditionMet: true}))
		},
	}
	if err := start(h); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	golden.Compare(t, "testdata/operator/"+variant+".txt", describeOperator(t, reqs[0].raw))
}

// guideIDs matches the line of the skills section that lists the app
// guides, which grow with guides/ and so must not break the golden. It is
// replaced by <guide ids>; no such line exists until the skills section
// does.
var guideIDs = regexp.MustCompile(`(?m)^App guides, read the same way.*$`)

// describeOperator is a request's system prompt and tools as a golden file
// holds them.
func describeOperator(t *testing.T, raw string) string {
	t.Helper()
	var body struct {
		System json.RawMessage
		Tools  []map[string]json.RawMessage
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	var system string
	if json.Unmarshal(body.System, &system) != nil {
		var blocks []struct{ Text string }
		if err := json.Unmarshal(body.System, &blocks); err != nil {
			t.Fatalf("system: %v", err)
		}
		for i, b := range blocks {
			if i > 0 {
				system += "\n"
			}
			system += b.Text
		}
	}
	system = guideIDs.ReplaceAllString(system, "<guide ids>")

	var out strings.Builder
	out.WriteString("=== system prompt\n" + system + "\n\n=== tool names\n")
	var owned []string
	for _, tl := range body.Tools {
		name := jsonString(t, tl["name"])
		out.WriteString(name + "\n")
		if name == finishName || name == rememberName || name == "skill" {
			owned = append(owned, name)
		}
	}
	for _, name := range owned {
		i := slices.IndexFunc(body.Tools, func(tl map[string]json.RawMessage) bool { return jsonString(t, tl["name"]) == name })
		tl := body.Tools[i]
		fmt.Fprintf(&out, "\n=== tool %s\ndescription:\n%s\nschema:\n%s\n", name, jsonString(t, tl["description"]), indentJSON(t, tl["input_schema"]))
		var others []string
		for k := range tl {
			if k != "name" && k != "description" && k != "input_schema" {
				others = append(others, k)
			}
		}
		slices.Sort(others)
		for _, k := range others {
			fmt.Fprintf(&out, "%s: %s\n", k, indentJSON(t, tl[k]))
		}
	}
	return out.String()
}

func jsonString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("%s is not a string: %v", raw, err)
	}
	return s
}

// indentJSON is raw as indented lines with <, > and & as they are.
func indentJSON(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
