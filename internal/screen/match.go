// Matching text on a screen, as phone_wait_for, phone_batch and RPA checks do.

package screen

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ContainsText reports whether label contains text, ignoring case. Where a
// script puts spaces between words, the text must match whole words, so
// waiting for "Stop" is not answered by the "Stopwatch" tab already on the
// screen; Chinese, Japanese, Korean and Thai text matches anywhere, as
// their words run together.
func ContainsText(label, text string) bool {
	l, t := strings.ToLower(label), strings.ToLower(text)
	if t == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(t)
	last, _ := utf8.DecodeLastRuneInString(t)
	for i := 0; i <= len(l); {
		j := strings.Index(l[i:], t)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(t)
		before, _ := utf8.DecodeLastRuneInString(l[:start])
		after, _ := utf8.DecodeRuneInString(l[end:])
		if !(wordRune(before) && wordRune(first)) && !(wordRune(last) && wordRune(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(l[start:])
		i = start + size
	}
	return false
}

// wordRune reports whether r is a letter or digit of a script that
// separates its words with spaces.
func wordRune(r rune) bool {
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return false
	}
	return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul,
		unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// MatchElements returns the elements of view whose label shows text
// (ContainsText), of role unless that is "". Never one that stands in for
// what Automan hid (Element.Hidden). Text read from the screen's picture
// that lies on a matching element of the tree is that element's text read
// again and does not count twice.
func MatchElements(view *Screen, text, role string) []Element {
	if view == nil {
		return nil
	}
	var tree, ocr []Element
	for _, e := range view.Elements {
		if e.Hidden || (role != "" && e.Role != role) || !ContainsText(e.Label, text) {
			continue
		}
		if e.Source == SourceOCR {
			ocr = append(ocr, e)
		} else {
			tree = append(tree, e)
		}
	}
	hits := tree
	for _, o := range ocr {
		on := false
		for _, t := range tree {
			if !o.Bounds.Empty() && t.Bounds.Contains(o.Bounds.Center()) {
				on = true
				break
			}
		}
		if !on {
			hits = append(hits, o)
		}
	}
	return hits
}

// CheckSwitch reports whether the one switch labelled label on view is in
// state wantOn. When no switch or more than one matches, or the switch is in
// the other state, ok is false and reason says why.
func CheckSwitch(view *Screen, label string, wantOn bool) (ok bool, reason string) {
	if view == nil {
		return false, "no screen available"
	}
	hits := MatchElements(view, label, RoleSwitch)
	switch {
	case len(hits) == 0:
		return false, fmt.Sprintf("no switch labelled %q is on the screen", label)
	case len(hits) > 1:
		return false, fmt.Sprintf("%d switches labelled %q are on the screen (%s)", len(hits), label, HitList(hits))
	}
	on := hits[0].Has(StateChecked)
	if on == wantOn {
		return true, ""
	}
	got := "off"
	if on {
		got = "on"
	}
	return false, fmt.Sprintf("switch %q is %s", hits[0].Label, got)
}

// HitList lists elements as the agent reads them, the first ten.
func HitList(hits []Element) string {
	var lines []string
	for i, e := range hits {
		if i == 10 {
			lines = append(lines, fmt.Sprintf("and %d more", len(hits)-i))
			break
		}
		lines = append(lines, e.Line())
	}
	return strings.Join(lines, "; ")
}
