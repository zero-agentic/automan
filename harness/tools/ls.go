package tools

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/schema"
)

var lsSchema = schema.Obj(schema.Properties{
	"path":  schema.Opt(schema.Str(schema.Schema{"description": "Directory to list (default: current directory)"})),
	"limit": schema.Opt(schema.Num(schema.Schema{"description": "Maximum number of entries to return (default: 500)"})),
}, schema.Schema{"open": true})

const lsDefaultLimit = 500

// LsToolDetails are a listing's details.
type LsToolDetails struct {
	Truncation        *TruncationResult `json:"truncation,omitempty"`
	EntryLimitReached int               `json:"entryLimitReached,omitempty"`
}

// LsOperations are how ls reaches folders.
type LsOperations interface {
	Exists(path string) bool
	// Stat follows symlinks.
	Stat(path string) (fs.FileInfo, error)
	// Readdir are the names in a folder.
	Readdir(path string) ([]string, error)
}

type localLsOperations struct{}

func (localLsOperations) Exists(path string) bool               { return pathExists(path) }
func (localLsOperations) Stat(path string) (fs.FileInfo, error) { return os.Stat(path) }
func (localLsOperations) Readdir(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

// LsToolOptions are ls's options.
type LsToolOptions struct {
	// Operations default to the local file system.
	Operations LsOperations
}

// effectiveLimit is limit (def when absent) floored, at least 1.
func effectiveLimit(params map[string]any, def int) int {
	limit, ok := numberParam(params, "limit")
	if !ok {
		return def
	}
	return int(math.Max(1, math.Min(math.Floor(limit), math.MaxInt32)))
}

// NewLsToolDefinition is the ls tool.
func NewLsToolDefinition(cwd string, o LsToolOptions) extensions.ToolDefinition {
	ops := o.Operations
	if ops == nil {
		ops = localLsOperations{}
	}
	return extensions.ToolDefinition{
		Name:  "ls",
		Label: "ls",
		Description: fmt.Sprintf("List directory contents. Returns entries sorted alphabetically, with '/' suffix for directories. Includes dotfiles. "+
			"Output is truncated to %d entries or %dKB (whichever is hit first).", lsDefaultLimit, DefaultMaxBytes/1024),
		PromptSnippet: "List directory contents",
		Annotations:   readOnly(),
		Parameters:    lsSchema,
		Execute: func(ctx context.Context, _ string, params map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
			if ctx.Err() != nil {
				return agent.AgentToolResult{}, errAborted
			}
			path, _ := stringParam(params, "path")
			if path == "" {
				path = "."
			}
			dirPath, err := ResolveToCwd(path, cwdOf(ec, cwd))
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			// A limit of 0 would list nothing and say "(empty directory)".
			limit := effectiveLimit(params, lsDefaultLimit)
			if !ops.Exists(dirPath) {
				return agent.AgentToolResult{}, fmt.Errorf("Path not found: %s", dirPath)
			}
			info, err := ops.Stat(dirPath)
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			if !info.IsDir() {
				return agent.AgentToolResult{}, fmt.Errorf("Not a directory: %s", dirPath)
			}
			entries, err := ops.Readdir(dirPath)
			if err != nil {
				return agent.AgentToolResult{}, fmt.Errorf("Cannot read directory: %s", err)
			}
			slices.SortStableFunc(entries, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
			var results []string
			limitReached := false
			for _, entry := range entries {
				if len(results) >= limit {
					limitReached = true
					break
				}
				info, err := ops.Stat(filepath.Join(dirPath, entry))
				if err != nil {
					// Entries that cannot be stat'ed are left out.
					continue
				}
				if info.IsDir() {
					entry += "/"
				}
				results = append(results, entry)
			}
			if ctx.Err() != nil {
				return agent.AgentToolResult{}, errAborted
			}
			if len(results) == 0 {
				return agent.TextResult("(empty directory)"), nil
			}
			// Bytes only: the entry count is capped already.
			t := TruncateHead(strings.Join(results, "\n"), TruncationOptions{MaxLines: math.MaxInt})
			output := t.Content
			var details LsToolDetails
			var notices []string
			if limitReached {
				notices = append(notices, fmt.Sprintf("%d entries limit reached. Use limit=%d for more", limit, limit*2))
				details.EntryLimitReached = limit
			}
			if t.Truncated {
				notices = append(notices, FormatSize(DefaultMaxBytes)+" limit reached")
				details.Truncation = &t
			}
			if len(notices) > 0 {
				output += "\n\n[" + strings.Join(notices, ". ") + "]"
			}
			res := agent.TextResult(output)
			if details != (LsToolDetails{}) {
				res.Details = &details
			}
			return res, nil
		},
	}
}
