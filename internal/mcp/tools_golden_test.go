package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"sort"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/golden"
)

// The tools an agent over MCP lists, with their descriptions and schemas,
// are a public contract: testdata/tools.json changes only in a commit that
// changes it on purpose (go test ./internal/mcp -run TestPublicToolList -update).
func TestPublicToolList(t *testing.T) {
	c := newHarness(t).connect(t, "agent")
	var tools []*sdk.Tool
	for tool, err := range c.cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tool)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tools); err != nil {
		t.Fatal(err)
	}
	const file = "testdata/tools.json"
	if *golden.Update {
		if err := os.WriteFile(file, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Errorf("the public tool list differs from %s (rerun with -update to see the change)", file)
	}
}
