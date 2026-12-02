package mcp

import (
	"context"
	"slices"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolNames returns the names of the tools Automan's server offers, sorted.
// They are the same for every server and session.
func ToolNames() []string { return slices.Clone(toolNames()) }

var toolNames = sync.OnceValue(func() []string {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, ct := sdk.NewInMemoryTransports()
	ss, err := (&Server{}).newSDK(false).Connect(ctx, st, nil)
	if err != nil {
		panic("mcp: listing the tools: " + err.Error())
	}
	defer ss.Close()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "tool-names"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		panic("mcp: listing the tools: " + err.Error())
	}
	defer cs.Close()
	var names []string
	for t, err := range cs.Tools(ctx, nil) {
		if err != nil {
			panic("mcp: listing the tools: " + err.Error())
		}
		names = append(names, t.Name)
	}
	slices.Sort(names)
	return names
})
