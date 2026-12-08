package tools

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A port of minimatch 11.0.9 and its brace-expansion, for POSIX paths.
//
// Extglobs are left out: patterns always behave as with minimatch's
// `noext: true`, so `+(a|b)`, `@(a)`, `!(a)` and the like are literal
// chars and `*` and `?` wildcards.
//
// Where JS works on UTF-16 units, this works on code points (runes):
// `?` and a class match one rune, and class ranges compare runes.
// nocase compares runes under Unicode simple case folding
// (unicode.SimpleFold), as JS RegExps with the `iu` flags do.

const (
	// longest pattern, in UTF-16 units
	maxPatternLength = 64 * 1024
	// the most body sections a ** walk recurses into
	maxGlobstarRecursion = 200
	// a numeric range with at least this many values is matched as
	// one item of a portion, rather than expanded
	rangeMin = 100

	expansionMax         = 100_000
	expansionMaxLength   = 4_000_000
	expansionMaxDepth    = 1_000
	expansionMaxRewrites = 1_000
)

type minimatchOptions struct {
	dot, nocase, nobrace, noglobstar, nonegate, nocomment, matchBase bool
}

// minimatch is a compiled glob pattern.
type minimatch struct {
	options minimatchOptions
	negate  bool
	// comment is set for patterns that match nothing: comments, and
	// patterns that are too long (minimatch throws on those)
	comment bool
	// empty is set for the empty pattern, which only matches ""
	empty bool
	// set holds one row of portions per expanded pattern
	set [][]portion
	// the rune that marks numeric ranges in the expanded patterns, or 0
	rangeMark rune
}

// portion is one path portion of a pattern row: **, a literal string,
// or a matcher.
type portion struct {
	globstar bool
	lit      string
	m        *globMatcher
}

func newMinimatch(pattern string, o minimatchOptions) *minimatch {
	m := &minimatch{options: o}
	if utf16Len(pattern) > maxPatternLength {
		m.comment = true
		return m
	}
	m.make(pattern)
	return m
}

func (m *minimatch) make(pattern string) {
	if !m.options.nocomment && strings.HasPrefix(pattern, "#") {
		m.comment = true
		return
	}
	if pattern == "" {
		m.empty = true
		return
	}
	pattern = m.parseNegate(pattern)

	seen := map[string]bool{}
	var globParts [][]string
	for _, s := range m.expandBraces(pattern) {
		if seen[s] {
			continue
		}
		seen[s] = true
		globParts = append(globParts, slashSplit(s))
	}
	globParts = m.preprocess(globParts)

	m.set = make([][]portion, len(globParts))
	for i, parts := range globParts {
		row := make([]portion, len(parts))
		for j, p := range parts {
			row[j] = m.parse(p)
		}
		m.set[i] = row
	}
}

func (m *minimatch) parseNegate(pattern string) string {
	if m.options.nonegate {
		return pattern
	}
	n := 0
	for n < len(pattern) && pattern[n] == '!' {
		m.negate = !m.negate
		n++
	}
	return pattern[n:]
}

// expandBraces expands braces, except numeric ranges such as {0..999}
// with at least rangeMin values. Each of those stays in its pattern as
// `<mark>0..999<mark>`, for the matcher to test. If a range might be
// inside a [...] class, all of them are expanded instead.
func (m *minimatch) expandBraces(pattern string) []string {
	if m.options.nobrace {
		return braceExpand(pattern, m.options)
	}
	mark := rune(0xe000)
	for strings.ContainsRune(pattern, mark) {
		if mark++; mark > 0xf8ff {
			return braceExpand(pattern, m.options)
		}
	}
	marked, found := markRanges(pattern, string(mark))
	if !found {
		return braceExpand(pattern, m.options)
	}
	set := braceExpand(marked, m.options)
	for _, p := range set {
		for _, part := range strings.Split(p, "/") {
			c := strings.IndexByte(part, '[')
			if c != -1 && c < strings.LastIndex(part, string(mark)) {
				return braceExpand(pattern, m.options)
			}
		}
	}
	m.rangeMark = mark
	return set
}

// markRanges replaces each {lo..hi} that is not escaped, not a ${...}
// variable, and has at least rangeMin values with mark+lo..hi+mark.
func markRanges(pattern, mark string) (string, bool) {
	var b strings.Builder
	found := false
	last := 0
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '{' || (i > 0 && (pattern[i-1] == '\\' || pattern[i-1] == '$')) {
			continue
		}
		lo, hi, end, ok := scanRange(pattern, i+1)
		if !ok {
			continue
		}
		a, okA := safeInt(lo)
		z, okZ := safeInt(hi)
		if okA && okZ && absInt(a-z)+1 >= rangeMin {
			b.WriteString(pattern[last:i])
			b.WriteString(mark + lo + ".." + hi + mark)
			last = end
			found = true
		}
		i = end - 1
	}
	b.WriteString(pattern[last:])
	return b.String(), found
}

// scanRange reads `-?\d+\.\.-?\d+\}` at i, and returns the two ends and
// the index after the `}`.
func scanRange(s string, i int) (lo, hi string, end int, ok bool) {
	num := func(i int) int {
		j := i
		if j < len(s) && s[j] == '-' {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k == j {
			return -1
		}
		return k
	}
	j := num(i)
	if j == -1 || !strings.HasPrefix(s[j:], "..") {
		return "", "", 0, false
	}
	k := num(j + 2)
	if k == -1 || k >= len(s) || s[k] != '}' {
		return "", "", 0, false
	}
	return s[i:j], s[j+2 : k], k + 1, true
}

// preprocess turns ** into * with noglobstar, then collapses adjacent
// ** portions and resolves `<p>/..` portions (optimizationLevel 1).
func (m *minimatch) preprocess(globParts [][]string) [][]string {
	if m.options.noglobstar {
		for _, parts := range globParts {
			for j, p := range parts {
				if p == "**" {
					parts[j] = "*"
				}
			}
		}
	}
	for i, parts := range globParts {
		globParts[i] = levelOneOptimize(parts)
	}
	return globParts
}

func levelOneOptimize(parts []string) []string {
	set := make([]string, 0, len(parts))
	for _, part := range parts {
		prev := ""
		if len(set) > 0 {
			prev = set[len(set)-1]
		}
		if part == "**" && prev == "**" {
			continue
		}
		if part == ".." && prev != "" && prev != ".." && prev != "." && prev != "**" {
			set = set[:len(set)-1]
			continue
		}
		set = append(set, part)
	}
	if len(set) == 0 {
		return []string{""}
	}
	return set
}

func (m *minimatch) parse(pattern string) portion {
	if pattern == "**" {
		return portion{globstar: true}
	}
	if pattern == "" {
		return portion{}
	}
	hasMark := m.rangeMark != 0 && strings.ContainsRune(pattern, m.rangeMark)
	if !hasMark {
		// in nocase mode, a literal with cased chars still needs a matcher
		if lit, ok := literal(pattern); ok && !(m.options.nocase && hasCase(pattern)) {
			return portion{lit: lit}
		}
	}
	return portion{m: newGlobMatcher(pattern, m.options.nocase, m.options.dot, m.rangeMark)}
}

// slashSplit splits on runs of "/".
func slashSplit(p string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(p); i++ {
		if p[i] != '/' {
			continue
		}
		parts = append(parts, p[start:i])
		for i+1 < len(p) && p[i+1] == '/' {
			i++
		}
		start = i + 1
	}
	return append(parts, p[start:])
}

// match reports whether f matches; partial: whether f could be a directory on the way to a match.
func (m *minimatch) match(f string, partial bool) bool {
	if m.comment {
		return false
	}
	if m.empty {
		return f == ""
	}
	if f == "/" && partial {
		return true
	}
	ff := slashSplit(f)
	// the basename: the last non-empty portion
	filename := ff[len(ff)-1]
	for i := len(ff) - 2; filename == "" && i >= 0; i-- {
		filename = ff[i]
	}
	for _, row := range m.set {
		file := ff
		if m.options.matchBase && len(row) == 1 {
			file = []string{filename}
		}
		if m.matchRow(file, row, partial) {
			return !m.negate
		}
	}
	return m.negate
}

func (m *minimatch) matchRow(file []string, pattern []portion, partial bool) bool {
	for _, p := range pattern {
		if p.globstar {
			return m.matchGlobstar(file, pattern, partial, 0, 0)
		}
	}
	return m.matchOne(file, pattern, partial, 0, 0, len(file))
}

// bodySegment is a run of portions between two **, and the number of
// portions that it and the segments after it need.
type bodySegment struct {
	body []portion
	need int
}

func (m *minimatch) matchGlobstar(file []string, pattern []portion, partial bool, fileIndex, patternIndex int) bool {
	head, body, tail, segments := globstarParts(pattern, partial, patternIndex)
	if len(head) > 0 {
		headEnd := fileIndex + len(head)
		if !m.matchOne(file, head, partial, fileIndex, 0, headEnd) {
			return false
		}
		fileIndex += len(head)
	}
	// the tail must match the end of the file
	fileTailMatch := 0
	if len(tail) > 0 {
		if len(tail)+fileIndex > len(file) {
			return false
		}
		tailStart := len(file) - len(tail)
		if m.matchOne(file, tail, partial, tailStart, 0, len(file)) {
			fileTailMatch = len(tail)
		} else {
			// a/**/* matches a/b/: try again without the trailing ''
			if file[len(file)-1] != "" || fileIndex+len(tail) == len(file) {
				return false
			}
			tailStart--
			if !m.matchOne(file, tail, partial, tailStart, 0, len(file)) {
				return false
			}
			fileTailMatch = len(tail) + 1
		}
	}
	// a/**/b: the ** walks the portions between, which must not be dots
	if len(body) == 0 {
		sawSome := fileTailMatch > 0
		for i := fileIndex; i < len(file)-fileTailMatch; i++ {
			sawSome = true
			if m.dotty(file[i]) {
				return false
			}
		}
		return partial || sawSome
	}
	return m.matchGlobStarBodySections(file, segments, len(file)-fileTailMatch, fileIndex, 0, partial, 0, fileTailMatch > 0, map[int]bool{}) == triTrue
}

// globstarParts splits a row into the head before the first **, the
// body between the first and last **, the tail after the last **, and
// the body's segments. With partial, the body runs to the end and
// there is no tail.
func globstarParts(pattern []portion, partial bool, patternIndex int) (head, body, tail []portion, segments []bodySegment) {
	firstgs, lastgs := -1, -1
	for i := patternIndex; i < len(pattern); i++ {
		if pattern[i].globstar {
			if firstgs == -1 {
				firstgs = i
			}
			lastgs = i
		}
	}
	head = pattern[patternIndex:firstgs]
	switch {
	case partial:
		body = pattern[firstgs+1:]
	case lastgs > firstgs:
		body = pattern[firstgs+1 : lastgs]
		tail = pattern[lastgs+1:]
	default:
		tail = pattern[lastgs+1:]
	}
	segments = []bodySegment{{}}
	nonGsParts := 0
	nonGsPartsSums := []int{0}
	for _, b := range body {
		if b.globstar {
			nonGsPartsSums = append(nonGsPartsSums, nonGsParts)
			segments = append(segments, bodySegment{})
		} else {
			s := &segments[len(segments)-1]
			s.body = append(s.body, b)
			nonGsParts++
		}
	}
	for i := range segments {
		segments[i].need = nonGsParts - nonGsPartsSums[i]
	}
	return head, body, tail, segments
}

// tri is minimatch's true, false, and null ("no match, stop trying").
type tri int8

const (
	triFalse tri = iota
	triNull
	triTrue
)

func (m *minimatch) matchGlobStarBodySections(file []string, segments []bodySegment, fileLength, fileIndex, bodyIndex int, partial bool, globStarDepth int, sawTail bool, tried map[int]bool) tri {
	if bodyIndex >= len(segments) {
		// with partial, the body is the rest of the pattern, so it matches
		// if no portions are left, or only the '' of a trailing /
		if partial {
			return toTri(fileIndex >= fileLength || (fileIndex == fileLength-1 && file[fileIndex] == ""))
		}
		for i := fileIndex; i < fileLength; i++ {
			sawTail = true
			if m.dotty(file[i]) {
				return triFalse
			}
		}
		return toTri(sawTail)
	}
	bs := segments[bodyIndex]
	after := fileLength - bs.need
	if partial {
		after = fileLength
	}
	for fileIndex <= after {
		key := bodyIndex*(len(file)+1) + fileIndex
		if tried[key] {
			return triFalse
		}
		tried[key] = true
		ok := m.matchOne(file, bs.body, partial, fileIndex, 0, fileIndex+len(bs.body))
		// past the limit, no match: a false negative, for safety
		if ok && globStarDepth < maxGlobstarRecursion {
			sub := m.matchGlobStarBodySections(file, segments, fileLength, fileIndex+len(bs.body), bodyIndex+1, partial, globStarDepth+1, sawTail, tried)
			if sub != triFalse {
				return sub
			}
		}
		if fileIndex == after {
			break
		}
		if m.dotty(file[fileIndex]) {
			return triFalse
		}
		fileIndex++
	}
	if partial {
		return triTrue
	}
	return triNull
}

func toTri(b bool) tri {
	if b {
		return triTrue
	}
	return triFalse
}

// dotty reports whether ** can not walk the portion.
func (m *minimatch) dotty(f string) bool {
	return f == "." || f == ".." || (!m.options.dot && strings.HasPrefix(f, "."))
}

// matchOne matches file portions from fileIndex up to fileEnd against
// pattern portions from patternIndex, none of which is **.
func (m *minimatch) matchOne(file []string, pattern []portion, partial bool, fileIndex, patternIndex, fileEnd int) bool {
	fl := min(fileEnd, len(file))
	pl := len(pattern)
	fi, pi := fileIndex, patternIndex
	for ; fi < fl && pi < pl; fi, pi = fi+1, pi+1 {
		p := pattern[pi]
		if p.globstar || !portionMatch(p, file[fi]) {
			return false
		}
	}
	switch {
	case fi == fl && pi == pl:
		return true
	case fi == fl:
		// out of file: fine while walking towards a match
		return partial
	default:
		// out of pattern: only the '' of a trailing / may be left
		return fi == fl-1 && file[fi] == ""
	}
}

// portionMatch reports whether a portion that is not ** matches a path
// portion. An empty path portion only matches an empty pattern portion.
func portionMatch(p portion, f string) bool {
	if p.m == nil {
		return f == p.lit
	}
	return f != "" && p.m.test(f)
}

// classEnd returns the index of the `]` that closes the class at start,
// or -1.
func classEnd(pattern string, start int) int {
	i := start + 1
	if i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^') {
		i++
	}
	sawStart := false
	for ; i < len(pattern); i++ {
		c := pattern[i]
		if c == ']' && sawStart {
			return i
		}
		sawStart = true
		if c == '\\' {
			i++
		}
	}
	return -1
}

// literal returns the string a portion pattern matches if it has no
// magic. A class of one char, such as `[*]`, is a literal.
func literal(pattern string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '\\':
			// a trailing \ is a literal \
			if i++; i < len(pattern) {
				b.WriteByte(pattern[i])
			} else {
				b.WriteByte(c)
			}
		case '*', '?':
			return "", false
		case '[':
			end := classEnd(pattern, i)
			if end == -1 {
				b.WriteByte(c)
				continue
			}
			body := pattern[i+1 : end]
			if strings.HasPrefix(body, `\`) {
				body = body[1:]
			}
			if utf8.RuneCountInString(body) != 1 || pattern[i+1] == '!' || pattern[i+1] == '^' {
				return "", false
			}
			b.WriteString(body)
			i = end
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// hasCase reports whether s has chars that case folding can change.
func hasCase(s string) bool {
	if strings.ToUpper(s) != strings.ToLower(s) {
		return true
	}
	for _, r := range s {
		if unicode.SimpleFold(r) != r {
			return true
		}
	}
	return false
}

// globMatcher matches one path portion against a portion pattern.
type globMatcher struct {
	items  []globItem
	nocase bool
	dot    bool
}

type globItemKind int8

const (
	itemLit globItemKind = iota
	itemAny
	itemStar
	itemClass
	itemRange
)

// globItem is a literal rune, `?`, `*`, a [...] class, or a numeric range.
type globItem struct {
	kind  globItemKind
	ch    rune
	class *globClass
	rng   *globRange
}

var rangeBodyRe = regexp.MustCompile(`^(-?\d+)\.\.(-?\d+)$`)

func newGlobMatcher(pattern string, nocase, dot bool, mark rune) *globMatcher {
	g := &globMatcher{nocase: nocase, dot: dot}
	markStr := ""
	if mark != 0 {
		markStr = string(mark)
	}
	for i := 0; i < len(pattern); {
		c, size := utf8.DecodeRuneInString(pattern[i:])
		if mark != 0 {
			// a \ before a range would only escape its first char
			m := 0
			if c == '\\' && strings.HasPrefix(pattern[i+1:], markStr) {
				m = 1
			}
			if m == 1 || c == mark {
				start := i + m + len(markStr)
				if end := strings.Index(pattern[start:], markStr); end != -1 {
					end += start
					if r := rangeBodyRe.FindStringSubmatch(pattern[start:end]); r != nil {
						if rng, ok := numericRange(r[1], r[2]); ok {
							g.items = append(g.items, globItem{kind: itemRange, rng: rng})
							i = end + len(markStr)
							continue
						}
					}
				}
			}
		}
		switch c {
		case '\\':
			// a trailing \ is a literal \
			ch, n := c, 0
			if i+1 < len(pattern) {
				ch, n = utf8.DecodeRuneInString(pattern[i+1:])
			}
			g.items = append(g.items, globItem{kind: itemLit, ch: ch})
			i += 1 + n
			continue
		case '[':
			if cls, consumed := parseClass(pattern, i); consumed > 0 {
				g.items = append(g.items, globItem{kind: itemClass, class: cls})
				i += consumed
				continue
			}
			g.items = append(g.items, globItem{kind: itemLit, ch: c})
		case '*':
			g.items = append(g.items, globItem{kind: itemStar})
		case '?':
			g.items = append(g.items, globItem{kind: itemAny})
		default:
			g.items = append(g.items, globItem{kind: itemLit, ch: c})
		}
		i += size
	}
	return g
}

// test reports whether s, a path portion without "/", matches.
//
// Wildcards (`?`, `*`, classes) never match in "." or "..", and without
// dot they can not match the leading "." of s; a `*` can not even
// match the empty string there.
func (g *globMatcher) test(s string) bool {
	chars := []rune(s)
	n := len(chars)
	dots := s == "." || s == ".."
	dotStart := !g.dot && strings.HasPrefix(s, ".")
	restricted := func(i int) bool { return dots || (dotStart && i == 0) }
	w := n + 1
	// 0 unknown, 1 match, 2 no match
	memo := make([]int8, len(g.items)*w)
	var at func(k, i int) bool
	at = func(k, i int) bool {
		if k == len(g.items) {
			return i == n
		}
		if v := memo[k*w+i]; v != 0 {
			return v == 1
		}
		ok := false
		switch it := g.items[k]; it.kind {
		case itemLit:
			ok = i < n && g.litMatch(it.ch, chars[i]) && at(k+1, i+1)
		case itemAny:
			ok = i < n && !restricted(i) && at(k+1, i+1)
		case itemClass:
			ok = i < n && !restricted(i) && it.class.test(chars[i], g.nocase) && at(k+1, i+1)
		case itemStar:
			ok = !restricted(i) && (at(k+1, i) || (i < n && at(k, i+1)))
		case itemRange:
			for l := 1; l <= it.rng.maxLen && i+l <= n; l++ {
				if it.rng.has(chars[i:i+l]) && at(k+1, i+l) {
					ok = true
					break
				}
			}
		}
		memo[k*w+i] = 2
		if ok {
			memo[k*w+i] = 1
		}
		return ok
	}
	return at(0, 0)
}

func (g *globMatcher) litMatch(l, c rune) bool {
	return l == c || (g.nocase && sameFold(l, c))
}

// sameFold reports whether a and b are equal under simple case folding.
func sameFold(a, b rune) bool {
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

// globClass is a [...] class. It matches a rune if the rune is in pos
// (inverted by negate), or, for the negated POSIX classes such as
// [:graph:], if it is outside neg (inverted by negate).
type globClass struct {
	never  bool
	negate bool
	pos    []func(rune) bool
	neg    []func(rune) bool
}

func (c *globClass) test(r rune, nocase bool) bool {
	if c.never {
		return false
	}
	in := func(set []func(rune) bool) bool {
		for _, f := range set {
			if f(r) {
				return true
			}
		}
		if nocase {
			for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
				for _, f := range set {
					if f(o) {
						return true
					}
				}
			}
		}
		return false
	}
	sranges := len(c.pos) > 0 && in(c.pos) != c.negate
	snegs := len(c.neg) > 0 && in(c.neg) == c.negate
	return sranges || snegs
}

func runeRange(lo, hi rune) func(rune) bool {
	return func(r rune) bool { return lo <= r && r <= hi }
}

func inTables(ts ...*unicode.RangeTable) func(rune) bool {
	return func(r rune) bool { return unicode.In(r, ts...) }
}

// isOther is \p{C}, which includes unassigned code points.
func isOther(r rune) bool {
	return unicode.Is(unicode.C, r) ||
		!unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z)
}

func runeIn(chars string) func(rune) bool {
	return func(r rune) bool { return strings.ContainsRune(chars, r) }
}

func either(fs ...func(rune) bool) func(rune) bool {
	return func(r rune) bool {
		for _, f := range fs {
			if f(r) {
				return true
			}
		}
		return false
	}
}

// posixClasses maps each POSIX class to its chars, and whether the
// class is the chars outside them.
var posixClasses = []struct {
	name string
	has  func(rune) bool
	neg  bool
}{
	{"[:alnum:]", inTables(unicode.L, unicode.Nl, unicode.Nd), false},
	{"[:alpha:]", inTables(unicode.L, unicode.Nl), false},
	{"[:ascii:]", runeRange(0, 0x7f), false},
	{"[:blank:]", either(inTables(unicode.Zs), runeIn("\t")), false},
	{"[:cntrl:]", inTables(unicode.Cc), false},
	{"[:digit:]", inTables(unicode.Nd), false},
	{"[:graph:]", either(inTables(unicode.Z), isOther), true},
	{"[:lower:]", inTables(unicode.Ll), false},
	{"[:print:]", isOther, true},
	{"[:punct:]", inTables(unicode.P, unicode.S), false},
	{"[:space:]", either(inTables(unicode.Z), runeIn("\t\r\n\v\f")), false},
	{"[:upper:]", inTables(unicode.Lu), false},
	{"[:word:]", inTables(unicode.L, unicode.Nl, unicode.Nd, unicode.Pc), false},
	{"[:xdigit:]", either(runeRange('A', 'F'), runeRange('a', 'f'), runeRange('0', '9')), false},
}

// parseClass parses the class that starts at glob[pos], and returns it
// and the number of bytes it takes. If the class is not closed, it
// takes 0, and the `[` is a literal. Out of order ranges are dropped;
// if nothing is left, the class never matches and takes the rest of
// the glob.
func parseClass(glob string, pos int) (*globClass, int) {
	cls := &globClass{}
	never := &globClass{never: true}
	i := pos + 1
	sawStart, escaping := false, false
	endPos := pos
	rangeStart := rune(-1)
loop:
	for i < len(glob) {
		c, size := utf8.DecodeRuneInString(glob[i:])
		if (c == '!' || c == '^') && i == pos+1 {
			cls.negate = true
			i++
			continue
		}
		if c == ']' && sawStart && !escaping {
			endPos = i + 1
			break
		}
		sawStart = true
		if c == '\\' && !escaping {
			escaping = true
			i++
			continue
		}
		if c == '[' && !escaping {
			for _, pc := range posixClasses {
				if strings.HasPrefix(glob[i:], pc.name) {
					// [a-[] is fine, but not [a-[:alpha:]]
					if rangeStart >= 0 {
						return never, len(glob) - pos
					}
					i += len(pc.name)
					if pc.neg {
						cls.neg = append(cls.neg, pc.has)
					} else {
						cls.pos = append(cls.pos, pc.has)
					}
					continue loop
				}
			}
		}
		escaping = false
		if rangeStart >= 0 {
			if c > rangeStart {
				cls.pos = append(cls.pos, runeRange(rangeStart, c))
			} else if c == rangeStart {
				cls.pos = append(cls.pos, runeRange(c, c))
			}
			rangeStart = -1
			i += size
			continue
		}
		if strings.HasPrefix(glob[i+size:], "-]") {
			cls.pos = append(cls.pos, runeRange(c, c), runeRange('-', '-'))
			i += size + 1
			continue
		}
		if strings.HasPrefix(glob[i+size:], "-") {
			rangeStart = c
			i += size + 1
			continue
		}
		cls.pos = append(cls.pos, runeRange(c, c))
		i += size
	}
	if endPos < i {
		return nil, 0
	}
	if len(cls.pos) == 0 && len(cls.neg) == 0 {
		return never, len(glob) - pos
	}
	return cls, endPos - pos
}

// globRange matches the strings that brace expansion makes for
// {lo..hi}: each number in the range, with leading zeros to width if
// either end has one.
type globRange struct {
	lo, hi int64
	width  int
	maxLen int
}

func numericRange(loStr, hiStr string) (*globRange, bool) {
	lo, okLo := safeInt(loStr)
	hi, okHi := safeInt(hiStr)
	if !okLo || !okHi {
		return nil, false
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	r := &globRange{lo: lo, hi: hi}
	if isPadded(loStr) || isPadded(hiStr) {
		r.width = max(len(loStr), len(hiStr))
	}
	digits := max(len(strconv.FormatInt(absInt(lo), 10)), len(strconv.FormatInt(absInt(hi), 10)))
	r.maxLen = 1 + max(r.width, digits)
	return r, true
}

func (g *globRange) has(chars []rune) bool {
	neg := chars[0] == '-'
	d := chars
	if neg {
		d = chars[1:]
	}
	if len(d) == 0 {
		return false
	}
	for _, c := range d {
		if c < '0' || c > '9' {
			return false
		}
	}
	if g.width > 0 {
		want := g.width
		if neg {
			want--
		}
		if len(d) != want {
			return false
		}
	} else if len(d) > 1 && d[0] == '0' {
		return false
	}
	var v int64
	if digits := strings.TrimLeft(string(d), "0"); digits != "" {
		var err error
		if v, err = strconv.ParseInt(digits, 10, 64); err != nil {
			return false
		}
	}
	if neg {
		if v == 0 {
			return false
		}
		v = -v
	}
	return g.lo <= v && v <= g.hi
}

// safeInt parses a decimal integer that JS's Number.isSafeInteger accepts.
func safeInt(s string) (int64, bool) {
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || absInt(v) > 1<<53-1 {
		return 0, false
	}
	return v, true
}

func absInt(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func isPadded(s string) bool {
	s = strings.TrimPrefix(s, "-")
	return len(s) >= 2 && s[0] == '0' && s[1] >= '0' && s[1] <= '9'
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// isLineTerminator reports whether s[i:] starts with a char that a JS
// RegExp `.` does not match.
func isLineTerminator(s string, i int) bool {
	return s[i] == '\n' || s[i] == '\r' ||
		strings.HasPrefix(s[i:], "\u2028") || strings.HasPrefix(s[i:], "\u2029")
}

// braceExpand expands the brace sets in pattern, as minimatch does:
// a{b,c}d -> abd acd, a{0..3}d -> a0d a1d a2d a3d. Sets that can not
// expand, such as a{b}c, stay as they are.
func braceExpand(pattern string, o minimatchOptions) []string {
	if o.nobrace || !hasBraceSet(pattern) {
		return []string{pattern}
	}
	// brace expansion turns each escaped backslash into one backslash,
	// so double each pair to keep it escaped
	return expandBraceSets(strings.ReplaceAll(pattern, `\\`, `\\\\`), expansionMax)
}

// hasBraceSet reports whether s has a `{` and then a `}`, with no `{`
// or line terminator between.
func hasBraceSet(s string) bool {
	closeAhead := false
	for i := len(s) - 1; i >= 0; i-- {
		switch {
		case s[i] == '}':
			closeAhead = true
		case s[i] == '{':
			if closeAhead {
				return true
			}
		case isLineTerminator(s, i):
			closeAhead = false
		}
	}
	return false
}

// The brace-expansion module.

const (
	escSlash  = "\x00SLASH\x00"
	escOpen   = "\x00OPEN\x00"
	escClose  = "\x00CLOSE\x00"
	escComma  = "\x00COMMA\x00"
	escPeriod = "\x00PERIOD\x00"
)

var (
	numericSequenceRe = regexp.MustCompile(`^-?\d+\.\.-?\d+(?:\.\.-?\d+)?$`)
	alphaSequenceRe   = regexp.MustCompile(`^[a-zA-Z]\.\.[a-zA-Z](?:\.\.-?\d+)?$`)
)

func escapeBraces(s string) string {
	s = strings.ReplaceAll(s, `\\`, escSlash)
	s = strings.ReplaceAll(s, `\{`, escOpen)
	s = strings.ReplaceAll(s, `\}`, escClose)
	s = strings.ReplaceAll(s, `\,`, escComma)
	return strings.ReplaceAll(s, `\.`, escPeriod)
}

func unescapeBraces(s string) string {
	s = strings.ReplaceAll(s, escSlash, `\`)
	s = strings.ReplaceAll(s, escOpen, "{")
	s = strings.ReplaceAll(s, escClose, "}")
	s = strings.ReplaceAll(s, escComma, ",")
	return strings.ReplaceAll(s, escPeriod, ".")
}

// balancedMatch is the first balanced {...} in a string.
type balancedMatch struct {
	pre, body, post string
}

func balanced(str string) (balancedMatch, bool) {
	start, end, ok := balancedRange(str)
	if !ok {
		return balancedMatch{}, false
	}
	return balancedMatch{pre: str[:start], body: str[start+1 : end], post: str[end+1:]}, true
}

// balancedRange returns the indexes of the first `{` that has a
// matching `}`, and of that `}`.
func balancedRange(str string) (int, int, bool) {
	indexFrom := func(c byte, from int) int {
		if from >= len(str) {
			return -1
		}
		if i := strings.IndexByte(str[from:], c); i != -1 {
			return from + i
		}
		return -1
	}
	ai := strings.IndexByte(str, '{')
	bi := indexFrom('}', ai+1)
	i := ai
	if ai < 0 || bi <= 0 {
		return 0, 0, false
	}
	var begs []int
	left, right := len(str), -1
	for i >= 0 {
		if i == ai {
			begs = append(begs, i)
			ai = indexFrom('{', i+1)
		} else if len(begs) == 1 {
			return begs[0], bi, true
		} else {
			if len(begs) > 0 {
				beg := begs[len(begs)-1]
				begs = begs[:len(begs)-1]
				if beg < left {
					left, right = beg, bi
				}
			}
			bi = indexFrom('}', i+1)
		}
		if ai < bi && ai >= 0 {
			i = ai
		} else {
			i = bi
		}
	}
	if len(begs) > 0 && right != -1 {
		return left, right, true
	}
	return 0, 0, false
}

// parseCommaParts splits a set's body on the commas that are not in
// nested sets, like {a,{b,c},d}.
func parseCommaParts(str string) []string {
	var parts []string
	carry := ""
	for {
		m, ok := balanced(str)
		if !ok {
			tail := strings.Split(str, ",")
			tail[0] = carry + tail[0]
			return append(parts, tail...)
		}
		p := strings.Split(m.pre, ",")
		p[0] = carry + p[0]
		p[len(p)-1] += "{" + m.body + "}"
		if m.post == "" {
			return append(parts, p...)
		}
		carry = p[len(p)-1]
		parts = append(parts, p[:len(p)-1]...)
		str = m.post
	}
}

// expandBraceSets is brace-expansion's expand, with at most limit results.
func expandBraceSets(str string, limit int) []string {
	if str == "" {
		return []string{}
	}
	// Bash keeps a leading {} as it is
	if strings.HasPrefix(str, "{}") {
		str = `\{\}` + str[2:]
	}
	out := expandBraceSetsAt(escapeBraces(str), limit, 0, true)
	for i, s := range out {
		out[i] = unescapeBraces(s)
	}
	return out
}

// combineExpansions returns acc[a] + pre + values[v] for every pair, at
// most limit of them and expansionMaxLength UTF-16 units in all.
func combineExpansions(acc []string, pre string, values []string, limit int, dropEmpties bool) []string {
	var out []string
	length := 0
	for _, a := range acc {
		for _, v := range values {
			if len(out) >= limit {
				return out
			}
			expansion := a + pre + v
			// Bash drops empty results at the top level
			if dropEmpties && expansion == "" {
				continue
			}
			n := utf16Len(expansion)
			if length+n > expansionMaxLength {
				return out
			}
			out = append(out, expansion)
			length += n
		}
	}
	return out
}

// braceNumeric is a sequence end's number, or a letter's char code.
func braceNumeric(s string) float64 {
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v
	}
	return float64(s[0])
}

// jsNumber formats an integer float as JS's String() does.
func jsNumber(f float64) string {
	if f == 0 {
		return "0"
	}
	if math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'e', -1, 64)
}

// expandSequence returns the values of a numeric (1..5) or alphabetic
// (a..e..2) sequence body.
func expandSequence(body string, isAlphaSequence bool, limit int) []string {
	n := strings.Split(body, "..")
	x := braceNumeric(n[0])
	y := braceNumeric(n[1])
	width := len(n[0])
	if len(n[1]) > width {
		width = len(n[1])
	}
	incr := 1.0
	if len(n) == 3 {
		incr = math.Max(math.Abs(braceNumeric(n[2])), 1)
	}
	reverse := y < x
	if reverse {
		incr = -incr
	}
	pad := false
	for _, s := range n {
		pad = pad || isPadded(s)
	}
	out := []string{}
	length := 0
	for i := x; (reverse && i >= y || !reverse && i <= y) && len(out) < limit; i += incr {
		var c string
		if isAlphaSequence {
			if c = string(rune(i)); c == `\` {
				c = ""
			}
		} else {
			c = jsNumber(i)
			if need := width - len(c); pad && need > 0 {
				z := strings.Repeat("0", need)
				if i < 0 {
					c = "-" + z + c[1:]
				} else {
					c = z + c
				}
			}
		}
		if length+len(c) > expansionMaxLength {
			break
		}
		out = append(out, c)
		length += len(c)
	}
	return out
}

// hasCommaThenClose matches /,(?!,).*\}/: a comma not followed by a
// comma, then a `}` with no line terminator between.
func hasCommaThenClose(s string) bool {
	closeAhead := false
	for i := len(s) - 1; i >= 0; i-- {
		switch {
		case s[i] == '}':
			closeAhead = true
		case isLineTerminator(s, i):
			closeAhead = false
		case s[i] == ',' && closeAhead && (i+1 == len(s) || s[i+1] != ','):
			return true
		}
	}
	return false
}

// expandBraceSetsAt is brace-expansion's expand_: it takes the
// top-level sets left to right, combining the results so far in acc.
func expandBraceSetsAt(str string, limit, depth int, isTop bool) []string {
	// too deep: the rest is literal
	if depth > expansionMaxDepth {
		return []string{str}
	}
	acc := []string{""}
	rewrites := 0
	// Bash drops empty results, when the first top-level set is a
	// comma set
	dropEmpties := false
	firstGroup := true
	for {
		m, ok := balanced(str)
		if !ok {
			return combineExpansions(acc, str, []string{""}, limit, dropEmpties)
		}
		pre := m.pre
		if strings.HasSuffix(pre, "$") {
			acc = combineExpansions(acc, pre+"{"+m.body+"}", []string{""}, limit, dropEmpties && m.post == "")
			firstGroup = false
			if m.post == "" {
				break
			}
			str = m.post
			continue
		}
		isAlphaSequence := alphaSequenceRe.MatchString(m.body)
		isSequence := isAlphaSequence || numericSequenceRe.MatchString(m.body)
		isOptions := strings.Contains(m.body, ",")
		if !isSequence && !isOptions {
			// {a},b}
			if rewrites < expansionMaxRewrites && hasCommaThenClose(m.post) {
				rewrites++
				str = m.pre + "{" + m.body + escClose + m.post
				isTop = true
				continue
			}
			return combineExpansions(acc, pre+"{"+m.body+"}"+m.post, []string{""}, limit, dropEmpties)
		}
		if firstGroup {
			dropEmpties = isTop && !isSequence
			firstGroup = false
		}
		var values []string
		if isSequence {
			values = expandSequence(m.body, isAlphaSequence, limit)
		} else {
			n := parseCommaParts(m.body)
			if len(n) == 1 {
				// x{{a,b}}y -> x{a}y x{b}y
				n = expandBraceSetsAt(n[0], limit, depth+1, false)
				for i, s := range n {
					n[i] = "{" + s + "}"
				}
				if len(n) == 1 {
					acc = combineExpansions(acc, pre+n[0], []string{""}, limit, dropEmpties && m.post == "")
					if m.post == "" {
						break
					}
					str = m.post
					continue
				}
			}
			// values that would be dropped as empty do not count against limit
			dropsEmpties := dropEmpties && m.post == "" && pre == ""
			for _, a := range acc {
				if a != "" {
					dropsEmpties = false
					break
				}
			}
			valuesLength := 0
		outer:
			for _, part := range n {
				for _, v := range expandBraceSetsAt(part, limit, depth+1, false) {
					if dropsEmpties && v == "" {
						continue
					}
					if len(values) >= limit || valuesLength+utf16Len(v) > expansionMaxLength {
						break outer
					}
					values = append(values, v)
					valuesLength += utf16Len(v)
				}
			}
		}
		acc = combineExpansions(acc, pre, values, limit, dropEmpties && m.post == "")
		if m.post == "" {
			break
		}
		str = m.post
	}
	return acc
}
