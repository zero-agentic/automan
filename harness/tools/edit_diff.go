package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"
)

// Edit is one replacement of the edit tool: OldText, found once in the
// file, becomes NewText.
type Edit struct {
	OldText string `json:"oldText"`
	NewText string `json:"newText"`
}

// TextReplacement replaces MatchLength bytes at MatchIndex with NewText.
type TextReplacement struct {
	MatchIndex  int
	MatchLength int
	NewText     string
}

// NormalizeToLF turns CRLF and lone CR line endings into LF.
func NormalizeToLF(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// ApplyReplacementsToOriginal applies replacements matched in
// NormalizeToLF(original) to original itself. Text outside the replaced
// ranges keeps its bytes, line endings included. Line breaks in the new
// text get the line ending of the line where the replaced range starts.
// The result, normalized to LF, equals the replacements applied to the
// normalized content.
func ApplyReplacementsToOriginal(original string, replacements []TextReplacement) string {
	// Only CRLF changes length when normalizing: the LF of the n-th CRLF
	// (at original offset p) is at p - n in the normalized text.
	crlfBefore := 0
	nextCrlf := strings.Index(original, "\r\n")
	toOriginal := func(offset int) int {
		for nextCrlf != -1 && nextCrlf-crlfBefore < offset {
			crlfBefore++
			next := strings.Index(original[nextCrlf+2:], "\r\n")
			if next == -1 {
				nextCrlf = -1
			} else {
				nextCrlf += 2 + next
			}
		}
		return offset + crlfBefore
	}
	var b strings.Builder
	endsWithCr := false
	push := func(part string) {
		if part == "" {
			return
		}
		// A CR before a seam and an LF after it would merge into one CRLF:
		// an LF of its own keeps the line breaks the diff shows.
		if endsWithCr && part[0] == '\n' {
			b.WriteByte('\n')
		}
		b.WriteString(part)
		endsWithCr = part[len(part)-1] == '\r'
	}
	position := 0
	for _, r := range replacements {
		start := toOriginal(r.MatchIndex)
		push(original[position:start])
		if ending := lineEndingAt(original, start); ending == "\n" {
			push(r.NewText)
		} else {
			push(strings.ReplaceAll(r.NewText, "\n", ending))
		}
		position = toOriginal(r.MatchIndex + r.MatchLength)
	}
	push(original[position:])
	return b.String()
}

// lineEndingAt is the line ending of the line holding offset: its own LF
// or CRLF, or the line before's for an unterminated last line. A lone CR
// counts only in files without any LF.
func lineEndingAt(content string, offset int) string {
	lineFeed := strings.IndexByte(content[offset:], '\n')
	if lineFeed != -1 {
		lineFeed += offset
	} else {
		lineFeed = strings.LastIndexByte(content[:min(offset+1, len(content))], '\n')
	}
	if lineFeed == -1 {
		if strings.Contains(content, "\r") {
			return "\r"
		}
		return "\n"
	}
	if lineFeed > 0 && content[lineFeed-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// isJSSpace is JavaScript's white space and line terminators, which trim
// removes.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00A0', '\u1680', '\u2028', '\u2029', '\u202F', '\u205F', '\u3000', '\uFEFF':
		return true
	}
	return r >= '\u2000' && r <= '\u200A'
}

// fuzzyRune is what fuzzy matching makes of a quote, dash or space.
func fuzzyRune(r rune) rune {
	switch {
	case r >= '\u2018' && r <= '\u201B':
		return '\''
	case r >= '\u201C' && r <= '\u201F':
		return '"'
	case r >= '\u2010' && r <= '\u2015', r == '\u2212':
		return '-'
	case r == '\u00A0', r >= '\u2002' && r <= '\u200A', r == '\u202F', r == '\u205F', r == '\u3000':
		return ' '
	}
	return r
}

// NormalizeForFuzzyMatch is text as fuzzy matching sees it: NFKC, without
// trailing white space on any line, with ASCII quotes, hyphens and spaces
// for their Unicode kin.
func NormalizeForFuzzyMatch(text string) string {
	lines := strings.Split(norm.NFKC.String(text), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, isJSSpace)
	}
	return strings.Map(fuzzyRune, strings.Join(lines, "\n"))
}

// splitLinesWithEndings is content's lines, each with its "\n".
func splitLinesWithEndings(content string) []string {
	lines := strings.SplitAfter(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type lineSpan struct{ start, end int }

func lineSpans(content string) []lineSpan {
	var spans []lineSpan
	offset := 0
	for _, l := range splitLinesWithEndings(content) {
		spans = append(spans, lineSpan{offset, offset + len(l)})
		offset += len(l)
	}
	return spans
}

var errOutsideBase = errors.New("Replacement range is outside the base content.")

// replacementLineRange is the lines r touches: [startLine, endLine).
func replacementLineRange(lines []lineSpan, r TextReplacement) (int, int, error) {
	start, end := r.MatchIndex, r.MatchIndex+r.MatchLength
	startLine := slices.IndexFunc(lines, func(l lineSpan) bool { return start >= l.start && start < l.end })
	if startLine == -1 {
		return 0, 0, errOutsideBase
	}
	endLine := startLine
	for endLine < len(lines) && lines[endLine].end < end {
		endLine++
	}
	if endLine >= len(lines) {
		return 0, 0, errOutsideBase
	}
	return startLine, endLine + 1, nil
}

// applyReplacements applies replacements to content, whose first byte is
// at offset of what the replacements index.
func applyReplacements(content string, replacements []TextReplacement, offset int) string {
	result := content
	for i := len(replacements) - 1; i >= 0; i-- {
		r := replacements[i]
		at := r.MatchIndex - offset
		result = result[:at] + r.NewText + result[at+r.MatchLength:]
	}
	return result
}

// widenReplacementsToLines turns replacements matched against base, a
// normalized view of original, into replacements of original that keep its
// untouched lines. Each replacement widens to the lines it touches, which
// are rewritten from base; the other lines keep their original text.
func widenReplacementsToLines(original, base string, replacements []TextReplacement) ([]TextReplacement, error) {
	originalLines, baseLines := lineSpans(original), lineSpans(base)
	if len(originalLines) != len(baseLines) {
		return nil, errors.New("Cannot preserve unchanged lines because the base content has a different line count.")
	}
	type group struct {
		startLine, endLine int
		replacements       []TextReplacement
	}
	var groups []*group
	sorted := slices.Clone(replacements)
	slices.SortStableFunc(sorted, func(a, b TextReplacement) int { return a.MatchIndex - b.MatchIndex })
	for _, r := range sorted {
		start, end, err := replacementLineRange(baseLines, r)
		if err != nil {
			return nil, err
		}
		if len(groups) > 0 {
			if g := groups[len(groups)-1]; start < g.endLine {
				g.endLine = max(g.endLine, end)
				g.replacements = append(g.replacements, r)
				continue
			}
		}
		groups = append(groups, &group{start, end, []TextReplacement{r}})
	}
	out := make([]TextReplacement, len(groups))
	for i, g := range groups {
		groupStart, groupEnd := baseLines[g.startLine].start, baseLines[g.endLine-1].end
		originalStart := originalLines[g.startLine].start
		out[i] = TextReplacement{
			MatchIndex:  originalStart,
			MatchLength: originalLines[g.endLine-1].end - originalStart,
			NewText:     applyReplacements(base[groupStart:groupEnd], g.replacements, groupStart),
		}
	}
	return out, nil
}

// FuzzyMatchResult is where FuzzyFindText found a text.
type FuzzyMatchResult struct {
	Found       bool
	Index       int
	MatchLength int
	// UsedFuzzyMatch: no exact match, so Index and MatchLength are in
	// ContentForReplacement, the fuzzy-normalized content.
	UsedFuzzyMatch        bool
	ContentForReplacement string
}

// FuzzyFindText finds oldText in content: exactly, or else in fuzzy space
// (NormalizeForFuzzyMatch of both).
func FuzzyFindText(content, oldText string) FuzzyMatchResult {
	if i := strings.Index(content, oldText); i != -1 {
		return FuzzyMatchResult{Found: true, Index: i, MatchLength: len(oldText), ContentForReplacement: content}
	}
	fuzzyContent, fuzzyOldText := NormalizeForFuzzyMatch(content), NormalizeForFuzzyMatch(oldText)
	i := strings.Index(fuzzyContent, fuzzyOldText)
	if i == -1 {
		return FuzzyMatchResult{Index: -1, ContentForReplacement: content}
	}
	return FuzzyMatchResult{Found: true, Index: i, MatchLength: len(fuzzyOldText), UsedFuzzyMatch: true, ContentForReplacement: fuzzyContent}
}

// countOccurrences counts oldText in content in fuzzy space, as
// JavaScript's split counts: an empty text (white space alone) is between
// every two UTF-16 units.
func countOccurrences(content, oldText string) int {
	c, o := NormalizeForFuzzyMatch(content), NormalizeForFuzzyMatch(oldText)
	if o == "" {
		return len(utf16.Encode([]rune(c))) - 1
	}
	return strings.Count(c, o)
}

func notFoundError(path string, editIndex, totalEdits int) error {
	if totalEdits == 1 {
		return fmt.Errorf("Could not find the exact text in %s. The old text must match exactly including all whitespace and newlines.", path)
	}
	return fmt.Errorf("Could not find edits[%d] in %s. The oldText must match exactly including all whitespace and newlines.", editIndex, path)
}

func duplicateError(path string, editIndex, totalEdits, occurrences int) error {
	if totalEdits == 1 {
		return fmt.Errorf("Found %d occurrences of the text in %s. The text must be unique. Please provide more context to make it unique.", occurrences, path)
	}
	return fmt.Errorf("Found %d occurrences of edits[%d] in %s. Each oldText must be unique. Please provide more context to make it unique.", occurrences, editIndex, path)
}

func emptyOldTextError(path string, editIndex, totalEdits int) error {
	if totalEdits == 1 {
		return fmt.Errorf("oldText must not be empty in %s.", path)
	}
	return fmt.Errorf("edits[%d].oldText must not be empty in %s.", editIndex, path)
}

func noChangeError(path string, totalEdits int) error {
	if totalEdits == 1 {
		return fmt.Errorf("No changes made to %s. The replacement produced identical content. This might indicate an issue with special characters or the text not existing as expected.", path)
	}
	return fmt.Errorf("No changes made to %s. The replacements produced identical content.", path)
}

// AppliedEditsResult is content before and after the edits, with the
// sorted replacements of BaseContent that make NewContent.
type AppliedEditsResult struct {
	BaseContent  string
	NewContent   string
	Replacements []TextReplacement
}

// ApplyEditsToNormalizedContent applies edits to LF-normalized content.
// Every edit is matched against the same content and must be found once,
// with no overlaps. When any edit needs fuzzy matching, all are matched in
// fuzzy space, and the changed lines are laid over the content so the
// unchanged ones keep their bytes.
func ApplyEditsToNormalizedContent(normalized string, edits []Edit, path string) (AppliedEditsResult, error) {
	ne := make([]Edit, len(edits))
	for i, e := range edits {
		ne[i] = Edit{NormalizeToLF(e.OldText), NormalizeToLF(e.NewText)}
	}
	for i := range ne {
		if ne[i].OldText == "" {
			return AppliedEditsResult{}, emptyOldTextError(path, i, len(ne))
		}
	}
	usedFuzzy := slices.ContainsFunc(ne, func(e Edit) bool { return FuzzyFindText(normalized, e.OldText).UsedFuzzyMatch })
	base := normalized
	if usedFuzzy {
		base = NormalizeForFuzzyMatch(normalized)
	}
	type matched struct {
		editIndex int
		TextReplacement
	}
	var ms []matched
	for i, e := range ne {
		m := FuzzyFindText(base, e.OldText)
		if !m.Found {
			return AppliedEditsResult{}, notFoundError(path, i, len(ne))
		}
		if n := countOccurrences(base, e.OldText); n > 1 {
			return AppliedEditsResult{}, duplicateError(path, i, len(ne), n)
		}
		ms = append(ms, matched{i, TextReplacement{m.Index, m.MatchLength, e.NewText}})
	}
	slices.SortStableFunc(ms, func(a, b matched) int { return a.MatchIndex - b.MatchIndex })
	for i := 1; i < len(ms); i++ {
		if prev, cur := ms[i-1], ms[i]; prev.MatchIndex+prev.MatchLength > cur.MatchIndex {
			return AppliedEditsResult{}, fmt.Errorf("edits[%d] and edits[%d] overlap in %s. Merge them into one edit or target disjoint regions.", prev.editIndex, cur.editIndex, path)
		}
	}
	replacements := make([]TextReplacement, len(ms))
	for i, m := range ms {
		replacements[i] = m.TextReplacement
	}
	if usedFuzzy {
		var err error
		if replacements, err = widenReplacementsToLines(normalized, base, replacements); err != nil {
			return AppliedEditsResult{}, err
		}
	}
	newContent := applyReplacements(normalized, replacements, 0)
	if newContent == normalized {
		return AppliedEditsResult{}, noChangeError(path, len(ne))
	}
	return AppliedEditsResult{normalized, newContent, replacements}, nil
}

// GenerateUnifiedPatch is a unified patch of the change, with file headers
// only.
func GenerateUnifiedPatch(path, oldContent, newContent string, contextLines int) string {
	return createTwoFilesPatch(path, path, oldContent, newContent, contextLines)
}

// GenerateDiffString is a diff for display, with line numbers and
// contextLines around each change, and the first changed line of the new
// text (0 when none).
func GenerateDiffString(oldContent, newContent string, contextLines int) (string, int) {
	width := len(strconv.Itoa(max(countLines(oldContent), countLines(newContent))))
	output, first := formatDisplayDiff(diffLines(oldContent, newContent), 1, 1, width, contextLines)
	return strings.Join(output, "\n"), first
}

// countLines counts lines as strings.Split(text, "\n") would.
func countLines(text string) int { return strings.Count(text, "\n") + 1 }

// formatDisplayDiff formats jsdiff's line parts as display lines, numbering
// from the given 1-based old and new lines; first is the first changed
// line of the new text, 0 when none.
func formatDisplayDiff(parts []change, oldLine, newLine, width, contextLines int) (output []string, first int) {
	num := func(n int) string { return fmt.Sprintf("%*d", width, n) }
	skip := " " + strings.Repeat(" ", width) + " ..."
	lastWasChange := false
	for i, part := range parts {
		raw := strings.Split(part.value, "\n")
		if raw[len(raw)-1] == "" {
			raw = raw[:len(raw)-1]
		}
		if part.added || part.removed {
			if first == 0 {
				first = newLine
			}
			for _, line := range raw {
				if part.added {
					output = append(output, "+"+num(newLine)+" "+line)
					newLine++
				} else {
					output = append(output, "-"+num(oldLine)+" "+line)
					oldLine++
				}
			}
			lastWasChange = true
			continue
		}
		context := func(lines []string) {
			for _, line := range lines {
				output = append(output, " "+num(oldLine)+" "+line)
				oldLine++
				newLine++
			}
		}
		skipped := func(n int) {
			output = append(output, skip)
			oldLine += n
			newLine += n
		}
		leading := lastWasChange
		trailing := i < len(parts)-1 && (parts[i+1].added || parts[i+1].removed)
		switch {
		case leading && trailing:
			if len(raw) <= contextLines*2 {
				context(raw)
			} else {
				context(raw[:contextLines])
				skipped(len(raw) - 2*contextLines)
				context(raw[len(raw)-contextLines:])
			}
		case leading:
			shown := raw[:min(contextLines, len(raw))]
			context(shown)
			if n := len(raw) - len(shown); n > 0 {
				skipped(n)
			}
		case trailing:
			n := max(0, len(raw)-contextLines)
			if n > 0 {
				skipped(n)
			}
			context(raw[n:])
		default:
			oldLine += len(raw)
			newLine += len(raw)
		}
		lastWasChange = false
	}
	return output, first
}

// EditDiff is an edit's display diff and unified patch, as the edit tool's
// details give them.
type EditDiff struct {
	Diff  string `json:"diff"`
	Patch string `json:"patch"`
	// FirstChangedLine is the first changed line of the new file, 0 when
	// none.
	FirstChangedLine int `json:"firstChangedLine,omitempty"`
}

// diffWindowMarginLines are the unchanged lines diffed on each side of a
// replacement: well above the 4 shown, so jsdiff aligns a change within
// its window as over the whole file.
const diffWindowMarginLines = 32

// GenerateEditDiff diffs an edit only around its replacements, so time and
// memory follow the size of the change, not of the file. It matches
// GenerateDiffString and GenerateUnifiedPatch over the whole contents, but
// that jsdiff may align runs of repeated lines differently within a window.
func GenerateEditDiff(path, base, newContent string, replacements []TextReplacement, contextLines int) EditDiff {
	width := len(strconv.Itoa(max(countLines(base), countLines(newContent))))
	skip := " " + strings.Repeat(" ", width) + " ..."
	var output []string
	var hunks []hunk
	first := 0
	for _, w := range diffWindows(base, replacements) {
		oldText, newText := base[w.oldStart:w.oldEnd], newContent[w.newStart:w.newEnd]
		shown, f := formatDisplayDiff(diffLines(oldText, newText), w.oldLine+1, w.newLine+1, width, contextLines)
		if first == 0 {
			first = f
		}
		// Both windows around a run of unchanged lines mark it skipped; the
		// whole-file diff shows one marker.
		if len(output) > 0 && output[len(output)-1] == skip && len(shown) > 0 && shown[0] == skip {
			shown = shown[1:]
		}
		output = append(output, shown...)
		for _, h := range structuredPatch(path, path, oldText, newText, contextLines).hunks {
			h.oldStart += w.oldLine
			h.newStart += w.newLine
			hunks = append(hunks, h)
		}
	}
	return EditDiff{
		Diff:             strings.Join(output, "\n"),
		Patch:            formatPatch(patch{oldFileName: path, newFileName: path, hunks: hunks}),
		FirstChangedLine: first,
	}
}

// diffWindow is a matching range of the old and new contents around
// replacements: byte offsets and 0-based first lines.
type diffWindow struct {
	oldStart, oldEnd, oldLine int
	newStart, newEnd, newLine int
}

// lineStartBefore is the start of the line holding offset.
func lineStartBefore(text string, offset int) int {
	if offset == 0 {
		return 0
	}
	return strings.LastIndexByte(text[:offset], '\n') + 1
}

// diffWindows are whole-line windows with margin around replacements,
// which are sorted and disjoint; overlapping windows merge.
func diffWindows(base string, replacements []TextReplacement) []diffWindow {
	var windows []diffWindow
	offsetDelta, lineDelta, cursorOffset, cursorLine := 0, 0, 0, 0
	for _, r := range replacements {
		matchEnd := r.MatchIndex + r.MatchLength
		start := lineStartBefore(base, r.MatchIndex)
		for i := 0; i < diffWindowMarginLines && start > 0; i++ {
			start = lineStartBefore(base, start-1)
		}
		end := matchEnd
		for i := 0; i <= diffWindowMarginLines && end < len(base); i++ {
			from := end
			if i == 0 {
				from = max(matchEnd-1, r.MatchIndex)
			}
			if lf := strings.IndexByte(base[from:], '\n'); lf == -1 {
				end = len(base)
			} else {
				end = from + lf + 1
			}
		}
		rOffsetDelta := len(r.NewText) - r.MatchLength
		rLineDelta := strings.Count(r.NewText, "\n") - strings.Count(base[r.MatchIndex:matchEnd], "\n")
		if n := len(windows); n > 0 && start <= windows[n-1].oldEnd {
			prev := &windows[n-1]
			prev.oldEnd = max(prev.oldEnd, end)
			prev.newEnd = prev.oldEnd + offsetDelta + rOffsetDelta
		} else {
			cursorLine += strings.Count(base[cursorOffset:start], "\n")
			cursorOffset = start
			windows = append(windows, diffWindow{
				oldStart: start, oldEnd: end, oldLine: cursorLine,
				newStart: start + offsetDelta, newEnd: end + offsetDelta + rOffsetDelta, newLine: cursorLine + lineDelta,
			})
		}
		offsetDelta += rOffsetDelta
		lineDelta += rLineDelta
	}
	return windows
}

// ComputeEditsDiff is the diff edits would make to the file at path,
// without changing it, or the error the edit tool would give. The
// permission gate shows it before the call runs.
func ComputeEditsDiff(path string, edits []Edit, cwd string) (EditDiff, error) {
	absolutePath, err := ResolveToCwd(path, cwd)
	if err != nil {
		return EditDiff{}, err
	}
	if err := access(absolutePath, accessRead); err != nil {
		return EditDiff{}, editAccessError(path, err)
	}
	raw, err := os.ReadFile(absolutePath)
	if err != nil {
		return EditDiff{}, err
	}
	_, content := splitBom(string(raw))
	r, err := ApplyEditsToNormalizedContent(NormalizeToLF(content), edits, path)
	if err != nil {
		return EditDiff{}, err
	}
	return GenerateEditDiff(path, r.BaseContent, r.NewContent, r.Replacements, 4), nil
}

// splitBom splits a leading byte order mark from text.
func splitBom(text string) (bom, rest string) {
	if strings.HasPrefix(text, "\uFEFF") {
		return "\uFEFF", text[len("\uFEFF"):]
	}
	return "", text
}

// editAccessError is the edit tool's error for a file it cannot change:
// with Node's code for a system error ("Error code: ENOENT"), else the
// error's text.
func editAccessError(path string, err error) error {
	return fmt.Errorf("Could not edit file: %s. %s.", path, errorCode(err))
}

var errnoNames = map[syscall.Errno]string{
	syscall.ENOENT: "ENOENT", syscall.EACCES: "EACCES", syscall.EPERM: "EPERM", syscall.EISDIR: "EISDIR",
	syscall.ENOTDIR: "ENOTDIR", syscall.ELOOP: "ELOOP", syscall.ENAMETOOLONG: "ENAMETOOLONG", syscall.EROFS: "EROFS",
	syscall.EBUSY: "EBUSY", syscall.EEXIST: "EEXIST", syscall.EIO: "EIO", syscall.ENOSPC: "ENOSPC", syscall.EMFILE: "EMFILE",
}

// errorCode is how Node shows err: "Error code: ENOENT" for a system
// error, "Error: <text>" for another.
func errorCode(err error) string {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		if name, ok := errnoNames[errno]; ok {
			return "Error code: " + name
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "Error code: ENOENT"
	case errors.Is(err, fs.ErrPermission):
		return "Error code: EACCES"
	}
	return "Error: " + err.Error()
}
