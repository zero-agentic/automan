package secret

import (
	"bytes"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

// Masker replaces secret values in text, in the forms text holds them: as
// they are, JSON-escaped (with and without HTML escaping, and once more
// inside a JSON string) and percent-escaped for a URL. Base64 is not
// replaced. It keeps the Values, not their text.
type Masker struct{ values []Value }

// NewMasker is the masker of values; those with no text are left out.
func NewMasker(values []Value) *Masker {
	values = slices.DeleteFunc(slices.Clone(values), func(v Value) bool { return v.Len() == 0 })
	slices.SortStableFunc(values, func(a, b Value) int { return b.Len() - a.Len() })
	return &Masker{values}
}

// Replace is text with every value, in every form, replaced by its Mask.
func (m *Masker) Replace(text string) (out string) {
	m.Batch(func(replace func(string) string) { out = replace(text) })
	return out
}

// Batch calls use with Replace for many texts, which opens the values once.
// The text of the values is plain only inside the call.
func (m *Masker) Batch(use func(replace func(string) string)) {
	if len(m.values) == 0 {
		use(func(s string) string { return s })
		return
	}
	var pairs [][2]string
	var open func(i int)
	open = func(i int) {
		if i == len(m.values) {
			// A longer form first, so one inside another leaves none of it.
			slices.SortStableFunc(pairs, func(a, b [2]string) int { return len(b[0]) - len(a[0]) })
			oldnew := make([]string, 0, 2*len(pairs))
			for _, p := range pairs {
				oldnew = append(oldnew, p[0], p[1])
			}
			use(strings.NewReplacer(oldnew...).Replace)
			return
		}
		v := m.values[i]
		v.Open(func(plain string) error {
			for _, f := range forms(plain) {
				pairs = append(pairs, [2]string{f, v.Mask()})
			}
			open(i + 1)
			return nil
		})
	}
	open(0)
}

// forms are the texts a value is written as, without duplicates.
func forms(plain string) []string {
	out := []string{plain, url.QueryEscape(plain), url.PathEscape(plain)}
	inner := jsonInner(plain, true)
	out = append(out, inner, jsonInner(plain, false), jsonInner(inner, true))
	slices.Sort(out)
	return slices.Compact(out)
}

// jsonInner is s as a JSON string holds it, without the quotes.
func jsonInner(s string, escapeHTML bool) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(escapeHTML)
	enc.Encode(s)
	return strings.TrimSuffix(strings.TrimPrefix(b.String(), `"`), "\"\n")
}
