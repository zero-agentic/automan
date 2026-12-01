// Package golden compares what a test records, a fake server's requests,
// with the files that hold what it should be.
package golden

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// Update is the -update flag.
var Update = flag.Bool("update", false, "rewrite the golden files of the tests that record requests")

// IgnoredHeaders are set by Go's HTTP client, not by the code under test.
var IgnoredHeaders = []string{"Content-Length", "User-Agent", "Accept-Encoding"}

// longString is the length from which Pretty shortens a string.
const longString = 300

// Pretty is a body as indented lines, its keys in the order they were
// sent, its strings as they were written (escapes too), except that a
// long string is shortened. An object or array that fits on a line is one.
func Pretty(t *testing.T, data []byte) string {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var prev int64
	// token is the text of the scalar the decoder has just read.
	token := func() []byte {
		cur := dec.InputOffset()
		s := bytes.Trim(data[prev:cur], " \t\r\n,:")
		prev = cur
		return s
	}
	var walk func(indent string) string
	walk = func(indent string) string {
		tok, err := dec.Token()
		if err != nil {
			t.Fatalf("a request body is not JSON: %v\n%s", err, data)
		}
		d, ok := tok.(json.Delim)
		if !ok {
			return shorten(token())
		}
		prev = dec.InputOffset()
		open, closing := "{", "}"
		if d == '[' {
			open, closing = "[", "]"
		}
		var items []string
		for dec.More() {
			key := ""
			if d == '{' {
				dec.Token()
				key = shorten(token()) + ": "
			}
			items = append(items, key+walk(indent+"  "))
		}
		dec.Token()
		prev = dec.InputOffset()
		flat := open + strings.Join(items, ", ") + closing
		if len(flat) <= 100 && !strings.Contains(flat, "\n") {
			return flat
		}
		return open + "\n" + indent + "  " + strings.Join(items, ",\n"+indent+"  ") + "\n" + indent + closing
	}
	return walk("")
}

// shorten is a JSON string as written, or, when it is long, its start,
// its length and a hash of all of it.
func shorten(raw []byte) string {
	if len(raw) <= longString || raw[0] != '"' {
		return string(raw)
	}
	n := 60
	for n > 0 && !utf8.RuneStart(raw[n]) {
		n--
	}
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%s…<%d bytes, sha256 %s>\"", raw[:n], len(raw), hex.EncodeToString(sum[:6]))
}

// Compare compares got with the file at path, or, with -update, writes it.
func Compare(t *testing.T, path, got string) {
	t.Helper()
	if *Update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (running the test with -update writes it)", err)
	}
	if string(want) != got {
		t.Errorf("%s: the requests changed (-recorded, +now):\n%s", path, lineDiff(string(want), got))
	}
}

// lineDiff lists the lines that differ between a and b, with two lines of
// context.
func lineDiff(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	mx, my := x[pre:len(x)-suf], y[pre:len(y)-suf]
	// lcs[i][j] is the length of the longest common run of mx[i:] and
	// my[j:]; a diff too big for it is shown whole.
	type op struct {
		sign byte
		line string
	}
	var ops []op
	for _, l := range x[max(0, pre-2):pre] {
		ops = append(ops, op{' ', l})
	}
	if len(mx)*len(my) > 16_000_000 {
		for _, l := range mx {
			ops = append(ops, op{'-', l})
		}
		for _, l := range my {
			ops = append(ops, op{'+', l})
		}
	} else {
		lcs := make([][]int32, len(mx)+1)
		for i := range lcs {
			lcs[i] = make([]int32, len(my)+1)
		}
		for i := len(mx) - 1; i >= 0; i-- {
			for j := len(my) - 1; j >= 0; j-- {
				if mx[i] == my[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(mx) || j < len(my) {
			switch {
			case i < len(mx) && j < len(my) && mx[i] == my[j]:
				ops = append(ops, op{' ', mx[i]})
				i, j = i+1, j+1
			case i < len(mx) && (j == len(my) || lcs[i+1][j] >= lcs[i][j+1]):
				ops = append(ops, op{'-', mx[i]})
				i++
			default:
				ops = append(ops, op{'+', my[j]})
				j++
			}
		}
	}
	for _, l := range x[len(x)-suf : min(len(x), len(x)-suf+2)] {
		ops = append(ops, op{' ', l})
	}
	// Keep the changes and two lines around each.
	keep := make([]bool, len(ops))
	for i, o := range ops {
		if o.sign != ' ' {
			for k := max(0, i-2); k <= min(len(ops)-1, i+2); k++ {
				keep[k] = true
			}
		}
	}
	var out []string
	skipped := false
	for i, o := range ops {
		if !keep[i] {
			skipped = true
			continue
		}
		if skipped && len(out) > 0 {
			out = append(out, "  ...")
		}
		skipped = false
		out = append(out, string(o.sign)+" "+o.line)
	}
	if len(out) > 150 {
		out = append(out[:150], fmt.Sprintf("  ... %d more lines", len(out)-150))
	}
	return strings.Join(out, "\n")
}
