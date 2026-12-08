package tools

import (
	"slices"
	"strings"
	"testing"
)

// The expected values come from minimatch 11.0.9 with noext: true.

func TestMinimatch(t *testing.T) {
	cases := []struct {
		pattern string
		o       minimatchOptions
		path    string
		partial bool
		want    bool
	}{
		{"*.ts", minimatchOptions{dot: true}, "a.ts", false, true},
		{"*.ts", minimatchOptions{dot: true}, ".a.ts", false, true},
		{"*.ts", minimatchOptions{}, ".a.ts", false, false},
		{"src/**/*.ts", minimatchOptions{dot: true}, "src/a.ts", false, true},
		{"src/**/*.ts", minimatchOptions{dot: true}, "src/x/y/a.ts", false, true},
		{"src/**/*.ts", minimatchOptions{dot: true}, "pkg/src/a.ts", false, false},
		{"src/**", minimatchOptions{dot: true}, "src", false, false},
		{"src/**", minimatchOptions{dot: true}, "src/a", false, true},
		{"src/**", minimatchOptions{dot: true}, "src/a/b", false, true},
		{"src/**/*", minimatchOptions{dot: true}, "src", false, false},
		{"src/**/*", minimatchOptions{dot: true}, "src/a", false, true},
		{"src/**/*", minimatchOptions{dot: true}, "src/a/b", false, true},
		{"{src,some}/**/[et]*.spec.ts", minimatchOptions{dot: true}, "src/e.spec.ts", false, true},
		{"{src,some}/**/[et]*.spec.ts", minimatchOptions{dot: true}, "some/x/t1.spec.ts", false, true},
		{"{src,some}/**/[et]*.spec.ts", minimatchOptions{dot: true}, "src/a.spec.ts", false, false},
		{"{src,some}/**/[et]*.spec.ts", minimatchOptions{dot: true}, "other/e.spec.ts", false, false},
		{"src/[!x]&b (1).ts", minimatchOptions{dot: true}, "src/a&b (1).ts", false, true},
		{"src/[!x]&b (1).ts", minimatchOptions{dot: true}, "src/x&b (1).ts", false, false},
		{"src/\\*.ts", minimatchOptions{dot: true}, "src/*.ts", false, true},
		{"src/\\*.ts", minimatchOptions{dot: true}, "src/a.ts", false, false},
		{"src/a.ts", minimatchOptions{dot: true, nocase: true}, "src/A.ts", false, true},
		{"src/a.ts", minimatchOptions{dot: true}, "src/A.ts", false, false},
		{"/tmp/p/lib/*.ts", minimatchOptions{dot: true}, "/tmp/p/lib/b.ts", false, true},
		{"/tmp/p/lib/*.ts", minimatchOptions{dot: true}, "tmp/p/lib/b.ts", false, false},
		{"**/node_modules/**", minimatchOptions{dot: true}, "a/node_modules/b", false, true},
		{"**/node_modules/**", minimatchOptions{dot: true}, "node_modules/b", false, true},
		{"**/node_modules/**", minimatchOptions{dot: true}, "a/node_modules", false, false},
		{"src/**/*.ts", minimatchOptions{dot: true}, "src", true, true},
		{"src/**/*.ts", minimatchOptions{dot: true}, "src/x", true, true},
		{"src/**/*.ts", minimatchOptions{dot: true}, "lib", true, false},
		{"a/b/*.ts", minimatchOptions{dot: true}, "a", true, true},
		{"a/b/*.ts", minimatchOptions{dot: true}, "a/b", true, true},
		{"a/b/*.ts", minimatchOptions{dot: true}, "c", true, false},
		{"a/b/*.ts", minimatchOptions{dot: true}, "a/c", true, false},
		{"a/b/*.ts", minimatchOptions{dot: true}, "a/b/c/d", true, false},
		{"**/build", minimatchOptions{dot: true, nobrace: true}, "build", false, true},
		{"**/build", minimatchOptions{dot: true, nobrace: true}, "a/b/build", false, true},
		{"**/build", minimatchOptions{dot: true, nobrace: true}, "a/build/x", false, false},
		{"**/build", minimatchOptions{dot: true, nobrace: true}, ".a/build", false, true},
		{"build/**", minimatchOptions{dot: true, nobrace: true}, "build/x/y", false, true},
		{"build/**", minimatchOptions{dot: true, nobrace: true}, "build", false, false},
		{"build/**", minimatchOptions{dot: true, nobrace: true}, "a/build/x", false, false},
		{"{a,b}", minimatchOptions{dot: true, nobrace: true}, "a", false, false},
		{"{a,b}", minimatchOptions{dot: true, nobrace: true}, "{a,b}", false, true},
		{"*", minimatchOptions{}, ".a", false, false},
		{".*", minimatchOptions{}, ".a", false, true},
		{"a/*", minimatchOptions{}, "a/.b", false, false},
		{"**", minimatchOptions{}, ".a/b", false, false},
		{"**/b", minimatchOptions{}, "x/.a/b", false, false},
		{"?a", minimatchOptions{}, ".a", false, false},
		{"[.]a", minimatchOptions{}, ".a", false, true},
		{"*", minimatchOptions{dot: true}, ".", false, false},
		{"*", minimatchOptions{dot: true}, "..", false, false},
		{"**", minimatchOptions{dot: true}, "a/../b", false, false},
		{".*", minimatchOptions{dot: true}, "..", false, false},
		{"a/./b", minimatchOptions{}, "a/./b", false, true},
		{"a/./b", minimatchOptions{}, "a/b", false, false},
		{"a/../b", minimatchOptions{}, "b", false, true},
		{"a/../b", minimatchOptions{}, "a/../b", false, false},
		{"../*", minimatchOptions{}, "../a", false, true},
		{"!*.ts", minimatchOptions{}, "a.ts", false, false},
		{"!*.ts", minimatchOptions{}, "a.js", false, true},
		{"!!*.ts", minimatchOptions{}, "a.ts", false, true},
		{"!a", minimatchOptions{nonegate: true}, "!a", false, true},
		{"!a", minimatchOptions{nonegate: true}, "b", false, false},
		{"#a", minimatchOptions{}, "#a", false, false},
		{"#a", minimatchOptions{nocomment: true}, "#a", false, true},
		{"!#a", minimatchOptions{}, "b", false, true},
		{"", minimatchOptions{}, "", false, true},
		{"", minimatchOptions{}, "a", false, false},
		{"[a-c]x", minimatchOptions{}, "bx", false, true},
		{"[a-c]x", minimatchOptions{}, "dx", false, false},
		{"[!a-c]", minimatchOptions{}, "d", false, true},
		{"[^a]", minimatchOptions{}, "a", false, false},
		{"[[:alpha:]]", minimatchOptions{}, "é", false, true},
		{"[[:alpha:]]", minimatchOptions{}, "1", false, false},
		{"[[:digit:]]*", minimatchOptions{}, "1a", false, true},
		{"[[:upper:][:digit:]]", minimatchOptions{}, "Q", false, true},
		{"[![:space:]]", minimatchOptions{}, " ", false, false},
		{"[\\]]", minimatchOptions{}, "]", false, true},
		{"[z-a]", minimatchOptions{}, "z", false, false},
		{"[a-]", minimatchOptions{}, "-", false, true},
		{"[", minimatchOptions{}, "[", false, true},
		{"[]]", minimatchOptions{}, "]", false, true},
		{"[A-C]", minimatchOptions{nocase: true}, "b", false, true},
		{"É*", minimatchOptions{nocase: true}, "été", false, true},
		{"?", minimatchOptions{}, "é", false, true},
		{"??", minimatchOptions{}, "é", false, false},
		{"a?c", minimatchOptions{}, "a/c", false, false},
		{"a*", minimatchOptions{}, "a", false, true},
		{"a/**/b", minimatchOptions{}, "a/b", false, true},
		{"a/**/b", minimatchOptions{}, "a/x/y/b", false, true},
		{"a/**/b", minimatchOptions{}, "a/.x/b", false, false},
		{"a/**/b", minimatchOptions{dot: true}, "a/.x/b", false, true},
		{"a/**/b/**/c", minimatchOptions{}, "a/b/x/b/c", false, true},
		{"a/*", minimatchOptions{}, "a/b/", false, true},
		{"a/*/", minimatchOptions{}, "a/b", false, false},
		{"a/**/*", minimatchOptions{}, "a/b/", false, true},
		{"a/*", minimatchOptions{}, "a/", false, false},
		{"a/b", minimatchOptions{}, "a//b", false, true},
		{"a/*", minimatchOptions{}, "/a/b", false, false},
		{"a/**/b", minimatchOptions{noglobstar: true}, "a/x/y/b", false, false},
		{"a/**/b", minimatchOptions{noglobstar: true}, "a/x/b", false, true},
		{"*.ts", minimatchOptions{matchBase: true}, "a/b/c.ts", false, true},
		{"a/*.ts", minimatchOptions{matchBase: true}, "x/a/b.ts", false, false},
		{"a{b,c}d", minimatchOptions{}, "acd", false, true},
		{"{1..3}", minimatchOptions{}, "2", false, true},
		{"{01..03}", minimatchOptions{}, "02", false, true},
		{"{01..03}", minimatchOptions{}, "2", false, false},
		{"f{1..200000}", minimatchOptions{}, "f150000", false, true},
		{"f{1..200000}", minimatchOptions{}, "f0150000", false, false},
		{"{{1..200}}", minimatchOptions{}, "{5}", false, true},
		{"{-150..150}", minimatchOptions{}, "-42", false, true},
		{"/a/*", minimatchOptions{}, "/", true, true},
		{"**/x/*.ts", minimatchOptions{}, "a/b", true, true},
		{"a/b/c", minimatchOptions{}, "a/x", true, false},
		{"!a/b/*", minimatchOptions{}, "a", true, false},
	}
	for _, c := range cases {
		if got := newMinimatch(c.pattern, c.o).match(c.path, c.partial); got != c.want {
			t.Errorf("%q %+v match(%q, %v) = %v, want %v", c.pattern, c.o, c.path, c.partial, got, c.want)
		}
	}
}

func TestMinimatchLimits(t *testing.T) {
	deepPath := strings.Repeat("a/", 201) + "x"
	if newMinimatch(strings.Repeat("**/a/", 201)+"**", minimatchOptions{}).match(deepPath, false) {
		t.Error("201 body sections matched past the recursion limit")
	}
	if !newMinimatch(strings.Repeat("**/a/", 199)+"**", minimatchOptions{}).match(deepPath, false) {
		t.Error("199 body sections did not match")
	}
	long := newMinimatch(strings.Repeat("a", 64*1024+1), minimatchOptions{})
	if long.match(strings.Repeat("a", 64*1024+1), false) || long.match("/", true) {
		t.Error("a pattern over 64K matched")
	}
}

func TestBraceExpand(t *testing.T) {
	cases := []struct {
		pattern string
		want    []string
	}{
		{"a{b,c}d", []string{"abd", "acd"}},
		{"{1..3}", []string{"1", "2", "3"}},
		{"{a..c}", []string{"a", "b", "c"}},
		{"{01..03}", []string{"01", "02", "03"}},
		{"a{,b}", []string{"a", "ab"}},
		{"{a,{b,c}}", []string{"a", "b", "c"}},
		{"a{b,c{d,e}f}g", []string{"abg", "acdfg", "acefg"}},
		{"{a", []string{"{a"}},
		{"a}b", []string{"a}b"}},
		{"\\{a,b}", []string{"{a,b}"}},
		{"\\\\{a,b}", []string{"\\\\a", "\\\\b"}},
		{"{1..10..3}", []string{"1", "4", "7", "10"}},
		{"{3..1}", []string{"3", "2", "1"}},
		{"{a..e..2}", []string{"a", "c", "e"}},
		{"{-2..2}", []string{"-2", "-1", "0", "1", "2"}},
		{"{-05..3}", []string{"-05", "-04", "-03", "-02", "-01", "000", "001", "002", "003"}},
		{"a{b}c", []string{"a{b}c"}},
		{"${a,b}", []string{"${a,b}"}},
		{"{a},b}", []string{"a}", "b"}},
		{"{},a}b", []string{"{},a}b"}},
		{"a{},b}c", []string{"a}c", "abc"}},
		{"{,}", []string{}},
		{"{a,}", []string{"a"}},
		{"{x,y}{1,2}", []string{"x1", "x2", "y1", "y2"}},
		{"{X..b}", []string{"X", "Y", "Z", "[", "", "]", "^", "_", "`", "a", "b"}},
		{"{{a,b}}", []string{"{a}", "{b}"}},
		{"a/{b,c}/d", []string{"a/b/d", "a/c/d"}},
		{"{a,b}", []string{"a", "b"}},
	}
	for _, c := range cases {
		if got := braceExpand(c.pattern, minimatchOptions{}); !slices.Equal(got, c.want) {
			t.Errorf("braceExpand(%q) = %q, want %q", c.pattern, got, c.want)
		}
	}
	if got := braceExpand("{a,b}", minimatchOptions{nobrace: true}); !slices.Equal(got, []string{"{a,b}"}) {
		t.Errorf("nobrace: %q", got)
	}
	sizes := []struct {
		pattern string
		want    int
	}{
		{"{1..200000}", 100000},
		{strings.Repeat("{a,b}", 20), 100000},
		{strings.Repeat("{", 1100) + "a,b" + strings.Repeat("}", 1100), 1},
	}
	for _, c := range sizes {
		if got := len(braceExpand(c.pattern, minimatchOptions{})); got != c.want {
			t.Errorf("len(braceExpand(%.20q...)) = %d, want %d", c.pattern, got, c.want)
		}
	}
}
