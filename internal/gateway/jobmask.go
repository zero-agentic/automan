package gateway

import (
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/screen"
)

// The secret values of a job's table are masked in every read of a phone a
// job's session held last (device.job), at the one seam beside the one-time
// codes (observeOCR): elements, OCR lines and events, which refs, history,
// the transcript's kept form and every view of an agent are built from.
// Pictures are covered where masked elements are (coverCodes, shots.go), and
// results' messages pass the masks too (finish). Only exact text is matched:
// a value an app breaks over two lines or draws as a picture is not.

// maskWith calls use with a function that replaces every value of masks in a
// text with its mask, longest value first. The values are plain only inside
// the call.
func maskWith(masks []Mask, use func(mask func(string) string)) {
	masks = slices.DeleteFunc(slices.Clone(masks), func(m Mask) bool { return m.Value.Len() == 0 })
	if len(masks) == 0 {
		use(func(s string) string { return s })
		return
	}
	slices.SortStableFunc(masks, func(a, b Mask) int { return b.Value.Len() - a.Value.Len() })
	var oldnew []string
	var open func(i int)
	open = func(i int) {
		if i == len(masks) {
			use(strings.NewReplacer(oldnew...).Replace)
			return
		}
		masks[i].Value.Open(func(plain string) error {
			oldnew = append(oldnew, plain, masks[i].Value.Mask())
			open(i + 1)
			return nil
		})
	}
	open(0)
}

// maskText is text with the values of masks replaced.
func maskText(masks []Mask, text string) (out string) {
	if len(masks) == 0 || text == "" {
		return text
	}
	maskWith(masks, func(mask func(string) string) { out = mask(text) })
	return out
}

// maskElements masks the values in the labels, contents and hints of els and
// marks the elements it changed Masked, so that pictures cover them. It
// returns els itself when nothing changed, else a copy, and how many
// elements it masked.
func maskElements(masks []Mask, els []screen.Element) (out []screen.Element, n int) {
	out = els
	maskWith(masks, func(mask func(string) string) {
		for i, e := range els {
			label, content, hint := mask(e.Label), mask(e.Content), mask(e.Hint)
			if label == e.Label && content == e.Content && hint == e.Hint {
				continue
			}
			if n == 0 {
				out = slices.Clone(els)
			}
			out[i].Label, out[i].Content, out[i].Hint, out[i].Masked = label, content, hint, true
			n++
		}
	})
	return out, n
}

// maskEvents masks the values in the events' texts, in a copy.
func maskEvents(masks []Mask, evs []screen.Event) []screen.Event {
	if len(masks) == 0 || len(evs) == 0 {
		return evs
	}
	out := slices.Clone(evs)
	maskWith(masks, func(mask func(string) string) {
		for i := range out {
			out[i].Text = mask(out[i].Text)
		}
	})
	return out
}

// maskResult masks the words of r and of its steps.
func maskResult(masks []Mask, r *Result) {
	if len(masks) == 0 || r == nil {
		return
	}
	r.Message, r.Note = maskText(masks, r.Message), maskText(masks, r.Note)
	for _, st := range r.Steps {
		maskResult(masks, st)
	}
}

// jobMasks are the secret values of the job whose session last held the
// device, none when that was not a job's.
func (g *Gateway) jobMasks(d *device) []Mask {
	j := g.jobsOrNil()
	if j == nil {
		return nil
	}
	g.mu.Lock()
	job := d.job
	g.mu.Unlock()
	if job == "" {
		return nil
	}
	return j.Masks(job)
}
