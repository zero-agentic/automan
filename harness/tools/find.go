package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/schema"
)

var findSchema = schema.Obj(schema.Properties{
	"pattern": schema.Str(schema.Schema{"description": "Glob pattern relative to the search directory, e.g. 'src/**/*.ts'. Without '/', e.g. '*.ts', it matches file names at any depth"}),
	"path":    schema.Opt(schema.Str(schema.Schema{"description": "Directory to search in (default: current directory)"})),
	"limit":   schema.Opt(schema.Num(schema.Schema{"description": "Maximum number of results (default: 1000)"})),
}, schema.Schema{"open": true})

const findDefaultLimit = 1000

// FindToolDetails are a search's details.
type FindToolDetails struct {
	Truncation         *TruncationResult `json:"truncation,omitempty"`
	ResultLimitReached int               `json:"resultLimitReached,omitempty"`
}

// GlobOptions are what FindOperations.Glob leaves out and how many results
// it gives at most.
type GlobOptions struct {
	Ignore []string
	Limit  int
}

// FindOperations are another system's file search for find.
type FindOperations interface {
	Exists(path string) bool
	// Glob are the paths below cwd that match pattern, relative or
	// absolute.
	Glob(pattern, cwd string, o GlobOptions) ([]string, error)
}

// FindToolOptions are find's options.
type FindToolOptions struct {
	// Operations replace the local search, which walks the folder as fd
	// does.
	Operations FindOperations
}

// RelativizeFindResultPath is a result relative to the search folder,
// with slashes, a folder's trailing slash kept.
func RelativizeFindResultPath(result, searchPath string) string {
	trailing := strings.HasSuffix(result, string(filepath.Separator)) || filepath.Separator == '\\' && strings.HasSuffix(result, "/")
	rel := result
	if filepath.IsAbs(result) {
		if r, err := filepath.Rel(searchPath, result); err == nil {
			rel = r
		}
	}
	rel = strings.ReplaceAll(rel, string(filepath.Separator), "/")
	if trailing && !strings.HasSuffix(rel, "/") {
		rel += "/"
	}
	return rel
}

// NewFindToolDefinition is the find tool.
func NewFindToolDefinition(cwd string, o FindToolOptions) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:  "find",
		Label: "find",
		Description: fmt.Sprintf("Search for files by glob pattern. Returns matching file paths relative to the search directory. Respects .gitignore. "+
			"Output is truncated to %d results or %dKB (whichever is hit first).", findDefaultLimit, DefaultMaxBytes/1024),
		PromptSnippet: "Find files by glob pattern (respects .gitignore)",
		Annotations:   readOnly(),
		Parameters:    findSchema,
		Execute: func(ctx context.Context, _ string, params map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
			if ctx.Err() != nil {
				return agent.AgentToolResult{}, errAborted
			}
			pattern, _ := stringParam(params, "pattern")
			dir, _ := stringParam(params, "path")
			if dir == "" {
				dir = "."
			}
			searchPath, err := ResolveToCwd(dir, cwdOf(ec, cwd))
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			limit := effectiveLimit(params, findDefaultLimit)
			if o.Operations != nil {
				return globFind(ctx, o.Operations, pattern, searchPath, limit)
			}
			return localFind(ctx, pattern, searchPath, limit)
		},
	}
}

// globFind searches with another system's FindOperations.
func globFind(ctx context.Context, ops FindOperations, pattern, searchPath string, limit int) (agent.AgentToolResult, error) {
	if !ops.Exists(searchPath) {
		return agent.AgentToolResult{}, fmt.Errorf("Path not found: %s", searchPath)
	}
	if ctx.Err() != nil {
		return agent.AgentToolResult{}, errAborted
	}
	// One result past the limit tells "exactly N" from "more than N".
	results, err := ops.Glob(pattern, searchPath, GlobOptions{Ignore: []string{"**/node_modules/**", "**/.git/**"}, Limit: limit + 1})
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	if ctx.Err() != nil {
		return agent.AgentToolResult{}, errAborted
	}
	if len(results) == 0 {
		return agent.TextResult("No files found matching pattern"), nil
	}
	limitReached := len(results) > limit
	rel := make([]string, 0, min(len(results), limit))
	for _, r := range results[:min(len(results), limit)] {
		rel = append(rel, RelativizeFindResultPath(r, searchPath))
	}
	t := TruncateHead(strings.Join(rel, "\n"), TruncationOptions{MaxLines: math.MaxInt})
	return findResult(t, limit, limitReached, ""), nil
}

// findResult is a search's result with its notices; more is what the
// limit's notice suggests.
func findResult(t TruncationResult, limit int, limitReached bool, more string) agent.AgentToolResult {
	output := t.Content
	var details FindToolDetails
	var notices []string
	if limitReached {
		notices = append(notices, fmt.Sprintf("%d results limit reached%s", limit, more))
		details.ResultLimitReached = limit
	}
	if t.Truncated {
		notices = append(notices, FormatSize(DefaultMaxBytes)+" limit reached")
		details.Truncation = &t
	}
	if len(notices) > 0 {
		output += "\n\n[" + strings.Join(notices, ". ") + "]"
	}
	res := agent.TextResult(output)
	if details != (FindToolDetails{}) {
		res.Details = &details
	}
	return res
}

var leadingDotSlash = regexp.MustCompile(`^(?:\./)+`)

// localFind searches the folder as pi's fd search does: the pattern
// matches a name, or with a slash the path below searchPath (or the
// absolute path for an absolute pattern); an all-lowercase pattern
// ignores case; folders end with a slash; .gitignore rules apply.
func localFind(ctx context.Context, pattern, searchPath string, limit int) (agent.AgentToolResult, error) {
	if !isDirectory(searchPath) {
		return agent.AgentToolResult{}, fmt.Errorf("Path not found: %s", searchPath)
	}
	p := pattern
	if runtime.GOOS == "windows" {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	// fd's paths never hold "/./", so "./src/*.ts" would find nothing.
	p = leadingDotSlash.ReplaceAllString(p, "")
	if err := globError(p); err != nil {
		return agent.AgentToolResult{}, err
	}
	isPathPattern := strings.Contains(p, "/")
	isAbsolute := isPathPattern && (strings.HasPrefix(p, "/") || filepath.IsAbs(filepath.FromSlash(p)))
	// fd's 'src/**' matches below src, not src itself as minimatch's does.
	if isPathPattern && strings.HasSuffix(p, "/**") {
		p += "/*"
	}
	m := newMinimatch(p, minimatchOptions{dot: true, nocase: p == strings.ToLower(p)})
	subject := func(e walkEntry) string {
		switch {
		case isAbsolute:
			return filepath.ToSlash(e.path)
		case isPathPattern:
			return e.rel
		}
		return filepath.Base(e.path)
	}
	var stored []string
	count, outputBytes, limitReached := 0, 0, false
	w := &walker{ctx: ctx, allGit: !insideGitRepo(searchPath)}
	if isPathPattern {
		w.descend = func(e walkEntry) bool { return m.match(subject(e), true) }
	}
	w.visit = func(e walkEntry) bool {
		if !m.match(subject(e), false) {
			return true
		}
		if count == limit {
			limitReached = true
			return false
		}
		result := e.rel
		if e.isDir() {
			result += "/"
		}
		count++
		// What TruncateHead drops is counted, not kept.
		if outputBytes-1 <= DefaultMaxBytes {
			stored = append(stored, result)
		}
		outputBytes += len(result) + 1
		return true
	}
	w.walk(searchPath)
	if ctx.Err() != nil {
		return agent.AgentToolResult{}, errAborted
	}
	if count == 0 {
		if len(w.errs) > 0 {
			return agent.AgentToolResult{}, errors.Join(w.errs...)
		}
		return agent.TextResult("No files found matching pattern"), nil
	}
	t := TruncateHead(strings.Join(stored, "\n"), TruncationOptions{MaxLines: math.MaxInt})
	t.TotalLines, t.TotalBytes = count, outputBytes-1
	return findResult(t, limit, limitReached, fmt.Sprintf(". Use limit=%d for more, or refine pattern", limit*2)), nil
}

// insideGitRepo reports whether dir is in a git repository.
func insideGitRepo(dir string) bool {
	for d := dir; ; d = filepath.Dir(d) {
		if isGitRepo(d) {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// globError is fd's error for a glob it cannot parse, nil for a good one.
func globError(pattern string) error {
	fail := func(kind string) error { return fmt.Errorf("error parsing glob '%s': %s", pattern, kind) }
	rs := []rune(pattern)
	depth := 0
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '\\':
			if i++; i == len(rs) {
				return fail(`dangling '\'`)
			}
		case '[':
			j := i + 1
			if j < len(rs) && (rs[j] == '!' || rs[j] == '^') {
				j++
			}
			if j < len(rs) && rs[j] == ']' {
				j++
			}
			for ; j < len(rs) && rs[j] != ']'; j++ {
				if j+2 < len(rs) && rs[j+1] == '-' && rs[j+2] != ']' {
					if rs[j] > rs[j+2] {
						return fail(fmt.Sprintf("invalid range; '%c' > '%c'", rs[j], rs[j+2]))
					}
					j += 2
				}
			}
			if j == len(rs) {
				return fail("unclosed character class; missing ']'")
			}
			i = j
		case '{':
			depth++
		case '}':
			if depth == 0 {
				return fail("unopened alternate group; missing '{' (maybe escape '}' with '[}]'?)")
			}
			depth--
		}
	}
	if depth > 0 {
		return fail("unclosed alternate group; missing '}' (maybe escape '{' with '[{]'?)")
	}
	return nil
}
