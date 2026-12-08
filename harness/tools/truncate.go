package tools

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Truncation of tool output. Two independent limits apply, whichever is hit
// first: lines and bytes. Whole lines only, but for the tail's over-long
// last line.
const (
	DefaultMaxLines   = 2000
	DefaultMaxBytes   = 50 * 1024
	GrepMaxLineLength = 500 // runes per grep line
)

// TruncationResult is what truncation kept of a text.
type TruncationResult struct {
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
	// TruncatedBy is "lines", "bytes", or empty when nothing was cut.
	TruncatedBy string `json:"truncatedBy,omitempty"`
	TotalLines  int    `json:"totalLines"`
	TotalBytes  int    `json:"totalBytes"`
	OutputLines int    `json:"outputLines"`
	OutputBytes int    `json:"outputBytes"`
	// LastLinePartial: the tail kept only the end of an over-long last line.
	LastLinePartial bool `json:"lastLinePartial"`
	// FirstLineExceedsLimit: the head's first line alone is over the byte
	// limit, so nothing is kept.
	FirstLineExceedsLimit bool `json:"firstLineExceedsLimit"`
	MaxLines              int  `json:"maxLines"`
	MaxBytes              int  `json:"maxBytes"`
}

// TruncationOptions are the limits; zero is the default.
type TruncationOptions struct {
	MaxLines int
	MaxBytes int
}

func (o TruncationOptions) limits() (int, int) {
	maxLines, maxBytes := o.MaxLines, o.MaxBytes
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	return maxLines, maxBytes
}

// splitLinesForCounting splits content into lines, a final newline ending
// the last line rather than starting another.
func splitLinesForCounting(content string) []string {
	if content == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(content, "\n"), "\n")
}

func isBlankLine(line string) bool { return strings.TrimFunc(line, isJSSpace) == "" }

// FormatSize is a byte count for people: 512B, 1.5KB, 2.0MB.
func FormatSize(bytes int) string {
	switch {
	case bytes < 1024:
		return strconv.Itoa(bytes) + "B"
	case bytes < 1024*1024:
		return toFixed(float64(bytes)/1024, 1) + "KB"
	}
	return toFixed(float64(bytes)/(1024*1024), 1) + "MB"
}

// toFixed is JavaScript's x.toFixed(digits), which rounds a tie up.
func toFixed(x float64, digits int) string {
	p := math.Pow10(digits)
	return strconv.FormatFloat(math.Floor(x*p+0.5)/p, 'f', digits, 64)
}

// TruncateHead keeps the first lines of content, for file reads. It never
// keeps part of a line: a first line over the byte limit leaves the
// content empty, with FirstLineExceedsLimit.
func TruncateHead(content string, o TruncationOptions) TruncationResult {
	maxLines, maxBytes := o.limits()
	totalBytes := len(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)
	r := TruncationResult{TotalLines: totalLines, TotalBytes: totalBytes, MaxLines: maxLines, MaxBytes: maxBytes}
	if totalLines <= maxLines && totalBytes <= maxBytes {
		r.Content, r.OutputLines, r.OutputBytes = content, totalLines, totalBytes
		return r
	}
	r.Truncated = true
	if len(lines[0]) > maxBytes {
		r.TruncatedBy, r.FirstLineExceedsLimit = "bytes", true
		return r
	}
	var out []string
	outputBytes := 0
	r.TruncatedBy = "lines"
	for i := 0; i < len(lines) && i < maxLines; i++ {
		lineBytes := len(lines[i])
		if i > 0 {
			lineBytes++
		}
		if outputBytes+lineBytes > maxBytes {
			r.TruncatedBy = "bytes"
			break
		}
		out = append(out, lines[i])
		outputBytes += lineBytes
	}
	if len(out) >= maxLines && outputBytes <= maxBytes {
		r.TruncatedBy = "lines"
	}
	r.Content = strings.Join(out, "\n")
	r.OutputLines, r.OutputBytes = len(out), len(r.Content)
	return r
}

// TruncateTail keeps the last lines of content, for command output. When
// the last line is over the byte limit, or only blank lines follow one
// that is, it keeps that line's end (LastLinePartial).
func TruncateTail(content string, o TruncationOptions) TruncationResult {
	maxLines, maxBytes := o.limits()
	totalBytes := len(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)
	r := TruncationResult{TotalLines: totalLines, TotalBytes: totalBytes, MaxLines: maxLines, MaxBytes: maxBytes}
	if totalLines <= maxLines && totalBytes <= maxBytes {
		r.Content, r.OutputLines, r.OutputBytes = content, totalLines, totalBytes
		return r
	}
	r.Truncated = true
	var out []string
	outputBytes := 0
	r.TruncatedBy = "lines"
	for i := len(lines) - 1; i >= 0 && len(out) < maxLines; i-- {
		line := lines[i]
		sep := 0
		if len(out) > 0 {
			sep = 1
		}
		lineBytes := len(line) + sep
		if outputBytes+lineBytes > maxBytes {
			r.TruncatedBy = "bytes"
			remaining := maxBytes - outputBytes - sep
			if len(out) == 0 || !isBlankLine(line) && allBlank(out) && remaining > 0 {
				cut := truncateStringToBytesFromEnd(line, remaining)
				out = append([]string{cut}, out...)
				outputBytes += sep + len(cut)
				r.LastLinePartial = true
			}
			break
		}
		out = append([]string{line}, out...)
		outputBytes += lineBytes
	}
	if len(out) >= maxLines && outputBytes <= maxBytes {
		r.TruncatedBy = "lines"
	}
	r.Content = strings.Join(out, "\n")
	r.OutputLines, r.OutputBytes = len(out), len(r.Content)
	return r
}

func allBlank(lines []string) bool {
	for _, l := range lines {
		if !isBlankLine(l) {
			return false
		}
	}
	return true
}

// truncateStringToBytesFromEnd is the end of s in at most maxBytes, starting
// at a whole character.
func truncateStringToBytesFromEnd(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

// TruncateLine cuts line to maxChars runes, marking the cut with
// "... [truncated]". Grep's lines use GrepMaxLineLength.
func TruncateLine(line string, maxChars int) (string, bool) {
	if utf8.RuneCountInString(line) <= maxChars {
		return line, false
	}
	return sliceHead(line, maxChars) + "... [truncated]", true
}

// sliceHead is at most the first n runes of s.
func sliceHead(s string, n int) string {
	for i := range s {
		if n <= 0 {
			return s[:i]
		}
		n--
	}
	return s
}
