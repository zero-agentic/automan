package tools

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// applyPatch applies a unified patch of one file to content, as jsdiff's
// applyPatch does for a patch that fits exactly.
func applyPatch(t *testing.T, content, patch string) string {
	t.Helper()
	header := regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+\d+(?:,\d+)? @@`)
	old := strings.SplitAfter(content, "\n")
	if old[len(old)-1] == "" {
		old = old[:len(old)-1]
	}
	var out []string
	at := 0
	lines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		m := header.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		start, _ := strconv.Atoi(m[1])
		if m[2] == "0" {
			start++
		}
		out = append(out, old[at:start-1]...)
		at = start - 1
		for i+1 < len(lines) && !strings.HasPrefix(lines[i+1], "@@") {
			i++
			l := lines[i]
			noNewline := i+1 < len(lines) && lines[i+1] == `\ No newline at end of file`
			text := l[1:] + "\n"
			if noNewline {
				text = l[1:]
				i++
			}
			switch l[0] {
			case ' ', '-':
				if at >= len(old) || old[at] != text {
					t.Fatalf("patch does not fit at line %d: %q", at+1, l)
				}
				if l[0] == ' ' {
					out = append(out, text)
				}
				at++
			case '+':
				out = append(out, text)
			}
		}
	}
	return strings.Join(append(out, old[at:]...), "")
}

// randomEditCase is content with sorted, disjoint replacements; distinct
// makes every line unique.
func randomEditCase(r *rand.Rand, distinct bool) (string, []TextReplacement, string) {
	lines := make([]string, r.IntN(400))
	for i := range lines {
		if distinct {
			lines[i] = fmt.Sprintf("line %d", i)
		} else {
			lines[i] = []string{"a", "b", "", "}"}[r.IntN(4)]
		}
	}
	content := strings.Join(lines, "\n")
	if r.IntN(2) == 0 {
		content += "\n"
	}
	var replacements []TextReplacement
	var b strings.Builder
	position := 0
	for i := range 1 + r.IntN(4) {
		if position >= len(content) {
			break
		}
		matchIndex := position + r.IntN(min(len(content)-position, 300))
		matchLength := 1 + r.IntN(min(len(content)-matchIndex, 120))
		newLines := make([]string, r.IntN(4))
		for j := range newLines {
			newLines[j] = fmt.Sprintf("new %d %d", i, j)
		}
		newText := ""
		if r.IntN(3) != 0 {
			newText = strings.Join(newLines, "\n")
			if r.IntN(2) == 0 {
				newText += "\n"
			}
		}
		replacements = append(replacements, TextReplacement{matchIndex, matchLength, newText})
		b.WriteString(content[position:matchIndex] + newText)
		position = matchIndex + matchLength
	}
	b.WriteString(content[min(position, len(content)):])
	return content, replacements, b.String()
}

func TestGenerateEditDiffMatchesTheWholeFile(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	for run := range 2000 {
		content, replacements, newContent := randomEditCase(r, true)
		if content == newContent {
			continue
		}
		got := GenerateEditDiff("f.txt", content, newContent, replacements, 4)
		diff, first := GenerateDiffString(content, newContent, 4)
		want := EditDiff{Diff: diff, Patch: GenerateUnifiedPatch("f.txt", content, newContent, 4), FirstChangedLine: first}
		if got != want {
			t.Fatalf("run %d:\n%+v\nwant\n%+v", run, got, want)
		}
	}
}

func TestGenerateEditDiffAppliesWhenLinesRepeat(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 2))
	for range 2000 {
		content, replacements, newContent := randomEditCase(r, false)
		if content == newContent {
			continue
		}
		if got := applyPatch(t, content, GenerateEditDiff("f.txt", content, newContent, replacements, 4).Patch); got != newContent {
			t.Fatalf("%q\npatched to %q\nwant %q", content, got, newContent)
		}
	}
	newText := strings.Repeat("x\n", 150000)
	d := GenerateEditDiff("f.txt", "a\nb\n", newText+"b\n", []TextReplacement{{0, 2, newText}}, 4)
	if applyPatch(t, "a\nb\n", d.Patch) != newText+"b\n" {
		t.Error("a replacement of many lines")
	}
	half := strings.Repeat(strings.Repeat("x", 99)+"\n", 100000)
	d = GenerateEditDiff("big.txt", half+"TARGET = 1\n"+half, half+"TARGET = 2\n"+half, []TextReplacement{{len(half), 10, "TARGET = 2"}}, 4)
	var changed []string
	for l := range strings.Lines(d.Diff) {
		if strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-") {
			changed = append(changed, strings.TrimSuffix(l, "\n"))
		}
	}
	if strings.Join(changed, "\n") != "-100001 TARGET = 1\n+100001 TARGET = 2" || d.FirstChangedLine != 100001 {
		t.Errorf("a change in a 20 MB file: %q", changed)
	}
}

func TestApplyReplacementsToOriginal(t *testing.T) {
	// An inserted CR line ending and a kept LF after it stay two breaks.
	if got := NormalizeToLF(ApplyReplacementsToOriginal("a\rb\nc", []TextReplacement{{2, 1, "\r"}})); got != "a\n\n\nc" {
		t.Errorf("inserted CR: %q", got)
	}
	// Whatever the line endings, the written text normalizes to the diffed.
	r := rand.New(rand.NewPCG(3, 3))
	endings := []string{"\n", "\r\n", "\r", ""}
	for range 3000 {
		var b strings.Builder
		for range r.IntN(12) + 1 {
			fmt.Fprintf(&b, "w%d", r.IntN(100))
			if r.IntN(5) == 0 {
				b.WriteString("  ")
			}
			b.WriteString(endings[r.IntN(4)])
		}
		original := b.String()
		normalized := NormalizeToLF(original)
		start := r.IntN(len(normalized))
		oldText := normalized[start:min(len(normalized), start+1+r.IntN(12))]
		newText := []string{"", "\n", "X\n", "\nY", "\r", "Z"}[r.IntN(6)]
		applied, err := ApplyEditsToNormalizedContent(normalized, []Edit{{oldText, newText}}, "f.txt")
		if err != nil {
			continue
		}
		if got := NormalizeToLF(ApplyReplacementsToOriginal(original, applied.Replacements)); got != applied.NewContent {
			t.Fatalf("%q with %q→%q: %q, want %q", original, oldText, newText, got, applied.NewContent)
		}
	}
}

func TestNormalizeForFuzzyMatch(t *testing.T) {
	for in, want := range map[string]string{
		"line one   \nline two\t\n":   "line one\nline two\n",
		"\u2018a\u2019 \u201Cb\u201D": `'a' "b"`,
		"1\u20135\u2014x\u2212y":      "1-5-x-y",
		"a\u00A0b\u2003c\u3000d":      "a b c d",
		"ＡＢＣ１２３ cafe\u0301 ﬁ ，（）":     "ABC123 café fi ,()",
	} {
		if got := NormalizeForFuzzyMatch(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
