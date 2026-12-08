package tools

import (
	"strings"
	"testing"
)

func TestTruncateHead(t *testing.T) {
	lines := func(n int, line string) string { return strings.TrimSuffix(strings.Repeat(line+"\n", n), "\n") }
	for _, c := range []struct {
		name                                 string
		content                              string
		o                                    TruncationOptions
		truncatedBy                          string
		totalLines, outputLines, outputBytes int
		firstLineExceeds                     bool
	}{
		{"fits", "a\nb\n", TruncationOptions{}, "", 2, 2, 4, false},
		{"empty", "", TruncationOptions{}, "", 0, 0, 0, false},
		{"by lines", lines(5, "x"), TruncationOptions{MaxLines: 3}, "lines", 5, 3, 5, false},
		{"by bytes", lines(5, "xxxx"), TruncationOptions{MaxBytes: 12}, "bytes", 5, 2, 9, false},
		{"first line over the bytes", "xxxxxxxxxx\ny", TruncationOptions{MaxBytes: 5}, "bytes", 2, 0, 0, true},
		// Every line fits, but not the final newline: by lines.
		{"over the bytes by a final newline", "xxxx\nyyyy\n", TruncationOptions{MaxBytes: 9}, "lines", 2, 2, 9, false},
	} {
		r := TruncateHead(c.content, c.o)
		if r.TruncatedBy != c.truncatedBy || r.TotalLines != c.totalLines || r.OutputLines != c.outputLines ||
			r.OutputBytes != c.outputBytes || r.FirstLineExceedsLimit != c.firstLineExceeds || r.Truncated != (c.truncatedBy != "") {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

func TestTruncateTail(t *testing.T) {
	r := TruncateTail("a\nb\nc\nd", TruncationOptions{MaxLines: 2})
	if r.Content != "c\nd" || r.TruncatedBy != "lines" {
		t.Errorf("by lines: %+v", r)
	}
	// An over-long last line keeps its end.
	r = TruncateTail("short\n"+strings.Repeat("é", 10), TruncationOptions{MaxBytes: 7})
	if r.Content != "ééé" || !r.LastLinePartial || r.TruncatedBy != "bytes" {
		t.Errorf("partial last line: %+v", r)
	}
	// Only blank lines after an over-long line: its end comes with them.
	r = TruncateTail(strings.Repeat("x", 20)+"\n\n", TruncationOptions{MaxBytes: 6})
	if r.Content != "xxxxx\n" || !r.LastLinePartial {
		t.Errorf("blank lines after a long one: %q %+v", r.Content, r)
	}
}

// TestTruncateLine is pi's surrogate test with runes for UTF-16 units: the
// cut never splits a character.
func TestTruncateLine(t *testing.T) {
	const emoji = "\U0001F600"
	if got, cut := TruncateLine(strings.Repeat("a", 499)+emoji+"tail", 500); got != strings.Repeat("a", 499)+emoji+"... [truncated]" || !cut {
		t.Errorf("an emoji at the limit: %q", got)
	}
	if got, cut := TruncateLine(strings.Repeat("é", 500), 500); got != strings.Repeat("é", 500) || cut {
		t.Errorf("500 runes are not cut: %q", got)
	}
	for n, want := range map[int]string{0: "", 1: emoji, 2: emoji + "x", 10: emoji + "x" + emoji} {
		if got := sliceHead(emoji+"x"+emoji, n); got != want {
			t.Errorf("sliceHead %d: %q, want %q", n, got, want)
		}
	}
}

func TestFormatSize(t *testing.T) {
	for bytes, want := range map[int]string{0: "0B", 1023: "1023B", 1024: "1.0KB", 1280: "1.3KB", 51200: "50.0KB", 1536 * 1024: "1.5MB"} {
		if got := FormatSize(bytes); got != want {
			t.Errorf("%d: %s, want %s", bytes, got, want)
		}
	}
}
