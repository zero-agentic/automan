package tools

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/schema"
)

var grepSchema = schema.Obj(schema.Properties{
	"pattern":    schema.Str(schema.Schema{"description": "Search pattern (regex or literal string)"}),
	"path":       schema.Opt(schema.Str(schema.Schema{"description": "Directory or file to search (default: current directory)"})),
	"glob":       schema.Opt(schema.Str(schema.Schema{"description": "Filter files by glob pattern relative to path, e.g. 'src/**/*.ts'. Without '/', e.g. '*.ts', it matches file names at any depth"})),
	"ignoreCase": schema.Opt(schema.Bool(schema.Schema{"description": "Case-insensitive search (default: false)"})),
	"literal":    schema.Opt(schema.Bool(schema.Schema{"description": "Treat pattern as literal string instead of regex (default: false)"})),
	"context":    schema.Opt(schema.Num(schema.Schema{"description": "Number of lines to show before and after each match (default: 0)"})),
	"limit":      schema.Opt(schema.Num(schema.Schema{"description": "Maximum number of matches to return (default: 100)"})),
}, schema.Schema{"open": true})

const grepDefaultLimit = 100

// GrepToolDetails are a search's details.
type GrepToolDetails struct {
	Truncation        *TruncationResult `json:"truncation,omitempty"`
	MatchLimitReached int               `json:"matchLimitReached,omitempty"`
	LinesTruncated    bool              `json:"linesTruncated,omitempty"`
}

// SearchOptions are a search of file contents.
type SearchOptions struct {
	// Path is the folder or file searched, absolute.
	Path       string
	Pattern    string
	IgnoreCase bool
	Literal    bool
	// Glob limits a folder's files, as ripgrep's --glob: relative to Path,
	// a name at any depth without a slash, "!" to leave files out.
	Glob string
	// Context is the lines shown around each match.
	Context int
}

// SearchLine is a line a search found, as ripgrep's JSON reports it.
type SearchLine struct {
	// Path is relative to a searched folder, or the searched file's.
	Path       string
	LineNumber int
	// Text is the line with its line ending.
	Text    string
	IsMatch bool
}

// GrepOperations are how grep searches.
type GrepOperations interface {
	// IsDirectory fails when the path does not exist.
	IsDirectory(path string) (bool, error)
	// Search reports the matching lines and their context to emit, file
	// by file in order, until emit returns false. Overlapping context is
	// reported once, and a match within another's context as a match.
	Search(ctx context.Context, o SearchOptions, emit func(SearchLine) bool) error
}

// GrepToolOptions are grep's options.
type GrepToolOptions struct {
	// Operations default to a local search that walks the folder as
	// ripgrep does.
	Operations GrepOperations
}

// NewGrepToolDefinition is the grep tool.
func NewGrepToolDefinition(cwd string, o GrepToolOptions) extensions.ToolDefinition {
	ops := o.Operations
	if ops == nil {
		ops = localGrepOperations{}
	}
	return extensions.ToolDefinition{
		Name:  "grep",
		Label: "grep",
		Description: fmt.Sprintf("Search file contents for a pattern. Returns matching lines with file paths and line numbers. Respects .gitignore. "+
			"Output is truncated to %d matches or %dKB (whichever is hit first). Long lines are truncated to %d chars.", grepDefaultLimit, DefaultMaxBytes/1024, GrepMaxLineLength),
		PromptSnippet: "Search file contents for patterns (respects .gitignore)",
		Annotations:   readOnly(),
		Parameters:    grepSchema,
		Execute: func(ctx context.Context, _ string, params map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
			if ctx.Err() != nil {
				return agent.AgentToolResult{}, errAborted
			}
			return grep(ctx, ops, params, cwdOf(ec, cwd))
		},
	}
}

var leadingGlobDotSlash = regexp.MustCompile(`^(!?)(?:\./)+`)

func grep(ctx context.Context, ops GrepOperations, params map[string]any, cwd string) (agent.AgentToolResult, error) {
	pattern, _ := stringParam(params, "pattern")
	dir, _ := stringParam(params, "path")
	if dir == "" {
		dir = "."
	}
	glob, _ := stringParam(params, "glob")
	searchPath, err := ResolveToCwd(dir, cwd)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	isDir, err := ops.IsDirectory(searchPath)
	if err != nil {
		return agent.AgentToolResult{}, fmt.Errorf("Path not found: %s", searchPath)
	}
	contextLines := 0
	if c, ok := numberParam(params, "context"); ok && c > 0 {
		contextLines = int(math.Min(math.Floor(c), math.MaxInt32))
	}
	limit := effectiveLimit(params, grepDefaultLimit)
	formatPath := func(p string) string {
		if isDir {
			if rel, err := filepath.Rel(searchPath, filepath.Join(searchPath, p)); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				return filepath.ToSlash(rel)
			}
		}
		return filepath.Base(p)
	}

	var lines []string
	outputBytes, outputLineCount, matchCount := 0, 0, 0
	matchLimitReached, linesTruncated := false, false
	lastFile := ""
	// Set at the last allowed match: its trailing context is still kept,
	// up to trailingContextEnd, and the limit's notice waits for one more
	// match.
	limitHit, trailingContextEnd, done := false, 0, false
	pushLine := func(l SearchLine, isMatch bool) {
		lastFile = l.Path
		// Only the line ending goes: a lone CR in a line is content.
		text := strings.TrimSuffix(strings.TrimSuffix(l.Text, "\n"), "\r")
		text, cut := TruncateLine(text, GrepMaxLineLength)
		linesTruncated = linesTruncated || cut
		line := fmt.Sprintf("%s-%d- %s", formatPath(l.Path), l.LineNumber, text)
		if isMatch {
			line = fmt.Sprintf("%s:%d: %s", formatPath(l.Path), l.LineNumber, text)
		}
		// What the byte cap drops is counted, not kept.
		if outputBytes-1 <= DefaultMaxBytes {
			lines = append(lines, line)
		}
		outputBytes += len(line) + 1
		outputLineCount++
	}
	emit := func(l SearchLine) bool {
		if !limitHit {
			pushLine(l, l.IsMatch)
			if l.IsMatch {
				if matchCount++; matchCount >= limit {
					limitHit, trailingContextEnd = true, l.LineNumber+contextLines
				}
			}
			return true
		}
		inWindow := l.Path == lastFile && l.LineNumber <= trailingContextEnd
		// A match in the last match's trailing context shows as context.
		if inWindow {
			pushLine(l, false)
		}
		// Only another match proves that the limit cut results off.
		if l.IsMatch {
			matchLimitReached = true
		}
		if matchLimitReached && !(inWindow && l.LineNumber < trailingContextEnd) {
			done = true
		}
		return !done
	}
	err = ops.Search(ctx, SearchOptions{
		Path: searchPath, Pattern: pattern,
		IgnoreCase: boolParam(params, "ignoreCase"), Literal: boolParam(params, "literal"),
		Glob: leadingGlobDotSlash.ReplaceAllString(glob, "$1"), Context: contextLines,
	}, emit)
	if ctx.Err() != nil {
		return agent.AgentToolResult{}, errAborted
	}
	if err != nil && !done {
		return agent.AgentToolResult{}, err
	}
	if matchCount == 0 {
		return agent.TextResult("No matches found"), nil
	}
	// Bytes only: the match limit caps the rows.
	t := TruncateHead(strings.Join(lines, "\n"), TruncationOptions{MaxLines: math.MaxInt})
	t.TotalLines, t.TotalBytes = outputLineCount, outputBytes-1
	output := t.Content
	var details GrepToolDetails
	var notices []string
	if matchLimitReached {
		notices = append(notices, fmt.Sprintf("%d matches limit reached. Use limit=%d for more, or refine pattern", limit, limit*2))
		details.MatchLimitReached = limit
	}
	if t.Truncated {
		notices = append(notices, FormatSize(DefaultMaxBytes)+" limit reached")
		details.Truncation = &t
	}
	if linesTruncated {
		notices = append(notices, fmt.Sprintf("Some lines truncated to %d chars. Use read tool to see full lines", GrepMaxLineLength))
		details.LinesTruncated = true
	}
	if len(notices) > 0 {
		output += "\n\n[" + strings.Join(notices, ". ") + "]"
	}
	res := agent.TextResult(output)
	if details != (GrepToolDetails{}) {
		res.Details = &details
	}
	return res, nil
}

// isDirectory reports whether path is a folder, a symlink by its target.
func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// localGrepOperations search the local file system as ripgrep does: the
// folder walked with its ignore files (.gitignore only inside a git
// repository), symlinks not followed, files with a NUL in their first
// 8 KB skipped, UTF-16 with a byte order mark decoded, a UTF-8 one
// dropped, and the pattern an RE2 regular expression.
type localGrepOperations struct{}

func (localGrepOperations) IsDirectory(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

func (localGrepOperations) Search(ctx context.Context, o SearchOptions, emit func(SearchLine) bool) error {
	expr := o.Pattern
	if o.Literal {
		expr = regexp.QuoteMeta(expr)
	}
	if o.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return fmt.Errorf("regex parse error: %w", err)
	}
	s := searcher{ctx: ctx, re: re, context: o.Context, emit: emit}
	if !isDirectory(o.Path) {
		s.file(o.Path, o.Path)
		return errors.Join(s.errs...)
	}
	var filter func(e walkEntry) bool
	if o.Glob != "" {
		negate := strings.HasPrefix(o.Glob, "!")
		r, ok := compileGitignoreRule(strings.TrimPrefix(o.Glob, "!"))
		if ok {
			g := &gitignore{base: o.Path, rules: []gitignoreRule{r}}
			filter = func(e walkEntry) bool {
				matched, _ := g.match(e.path, false)
				return matched != negate
			}
		}
	}
	w := &walker{ctx: ctx}
	w.visit = func(e walkEntry) bool {
		if !e.typ.IsRegular() || filter != nil && !filter(e) {
			return true
		}
		return s.file(e.path, e.rel)
	}
	w.walk(o.Path)
	return errors.Join(append(w.errs, s.errs...)...)
}

// searcher searches files line by line for a search.
type searcher struct {
	ctx     context.Context
	re      *regexp.Regexp
	context int
	emit    func(SearchLine) bool
	errs    []error
}

type numberedLine struct {
	n    int
	text []byte
}

// file searches the file at path, reported as name; false when emit
// stopped the search.
func (s *searcher) file(path, name string) bool {
	f, err := os.Open(path)
	if err != nil {
		s.errs = append(s.errs, err)
		return true
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	head, _ := r.Peek(binarySniffBytes)
	var in *bufio.Reader
	switch ok, bigEndian := utf16BOM(head); {
	case ok:
		data, err := io.ReadAll(r)
		if err != nil {
			s.errs = append(s.errs, err)
			return true
		}
		in = bufio.NewReader(strings.NewReader(decodeUTF16(data, bigEndian)))
	case looksBinary(head):
		return true
	default:
		if bytes.HasPrefix(head, []byte("\xEF\xBB\xBF")) {
			r.Discard(3)
		}
		in = r
	}
	var before []numberedLine
	after, last := 0, 0
	for n := 1; ; n++ {
		if s.ctx.Err() != nil {
			return false
		}
		line, err := in.ReadBytes('\n')
		if len(line) == 0 && err != nil {
			if err != io.EOF {
				s.errs = append(s.errs, err)
			}
			return true
		}
		if bytes.IndexByte(line, 0) != -1 {
			// Binary data: the rest of the file is not searched.
			return true
		}
		body := bytes.TrimSuffix(line, []byte("\n"))
		switch {
		case s.re.Match(body):
			for _, b := range before {
				if b.n > last && !s.emit(SearchLine{Path: name, LineNumber: b.n, Text: decodeUTF8(b.text)}) {
					return false
				}
			}
			before = before[:0]
			if !s.emit(SearchLine{Path: name, LineNumber: n, Text: decodeUTF8(line), IsMatch: true}) {
				return false
			}
			last, after = n, s.context
		case after > 0:
			after--
			last = n
			if !s.emit(SearchLine{Path: name, LineNumber: n, Text: decodeUTF8(line)}) {
				return false
			}
		case s.context > 0:
			if len(before) == s.context {
				before = append(before[:0], before[1:]...)
			}
			before = append(before, numberedLine{n, line})
		}
		if err != nil {
			return true
		}
	}
}
