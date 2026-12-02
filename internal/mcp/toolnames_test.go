package mcp

import (
	"context"
	"slices"
	"testing"
)

// ToolNames is what a live session lists, so a tool added to the server is
// known to whoever checks names against it.
func TestToolNamesAreTheSessionsTools(t *testing.T) {
	c := newHarness(t).connect(t, "agent")
	var live []string
	for tool, err := range c.cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		live = append(live, tool.Name)
	}
	slices.Sort(live)
	if got := ToolNames(); !slices.Equal(got, live) || !slices.Contains(got, "phone_tap") {
		t.Errorf("ToolNames %v, the session lists %v", got, live)
	}
}
