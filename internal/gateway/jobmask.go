package gateway

import (
	"reflect"
	"slices"

	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

// The secret values of a job's table are masked in every read of a phone a
// job's session held last (device.job), at the one seam beside the one-time
// codes (observeOCR): elements, OCR lines and events, which refs, history,
// the transcript's kept form and every view of an agent are built from.
// Pictures are covered where masked elements are (coverCodes, shots.go), and
// every text of a result passes the masks too (maskResult). Only the text a
// value is written as is matched: a value an app breaks over two lines or
// draws as a picture is not.

// maskerOf is the masker of the values of masks.
func maskerOf(masks []Mask) *secret.Masker {
	values := make([]secret.Value, len(masks))
	for i, m := range masks {
		values[i] = m.Value
	}
	return secret.NewMasker(values)
}

// maskText is text with the values of masks replaced.
func maskText(masks []Mask, text string) string {
	if len(masks) == 0 || text == "" {
		return text
	}
	return maskerOf(masks).Replace(text)
}

// maskElements masks the values in the labels, contents and hints of els and
// marks the elements it changed Masked, so that pictures cover them. It
// returns els itself when nothing changed, else a copy, and how many
// elements it masked.
func maskElements(masks []Mask, els []screen.Element) (out []screen.Element, n int) {
	out = els
	maskerOf(masks).Batch(func(mask func(string) string) {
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
	maskerOf(masks).Batch(func(mask func(string) string) {
		for i := range out {
			out[i].Text = mask(out[i].Text)
		}
	})
	return out
}

// maskResult masks every text r carries (Message, Note, Log, the screen's
// words, every step's, ...), found by reflection so that a field added to
// Result is masked without a line here. Plain string fields only: the
// named string types are codes, and a field tagged mask:"-" is an id or
// code the agent hands back as it is. A picture is covered where it is read
// (coverCodes). r's own fields are replaced; what they point to is copied
// before a change.
func maskResult(masks []Mask, r *Result) {
	if len(masks) == 0 || r == nil {
		return
	}
	maskerOf(masks).Batch(func(mask func(string) string) {
		v := reflect.ValueOf(r).Elem()
		if m, changed := maskedValue(v, mask); changed {
			v.Set(m)
		}
	})
}

var stringType = reflect.TypeFor[string]()

// maskedValue is v with every plain string in it masked, and whether any
// changed; when none did it is v itself. It follows pointers, slices,
// structs' exported fields and maps' values, and copies each of them on
// the way back, never writing to memory it was handed.
func maskedValue(v reflect.Value, mask func(string) string) (reflect.Value, bool) {
	switch v.Kind() {
	case reflect.String:
		if v.Type() != stringType {
			return v, false
		}
		if m := mask(v.String()); m != v.String() {
			return reflect.ValueOf(m), true
		}
	case reflect.Pointer:
		if v.IsNil() {
			return v, false
		}
		if e, changed := maskedValue(v.Elem(), mask); changed {
			p := reflect.New(v.Type().Elem())
			p.Elem().Set(e)
			return p, true
		}
	case reflect.Struct:
		var out reflect.Value
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() || f.Tag.Get("mask") == "-" {
				continue
			}
			if m, changed := maskedValue(v.Field(i), mask); changed {
				if !out.IsValid() {
					out = reflect.New(v.Type()).Elem()
					out.Set(v)
				}
				out.Field(i).Set(m)
			}
		}
		if out.IsValid() {
			return out, true
		}
	case reflect.Slice:
		var out reflect.Value
		for i := range v.Len() {
			if m, changed := maskedValue(v.Index(i), mask); changed {
				if !out.IsValid() {
					out = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
					reflect.Copy(out, v)
				}
				out.Index(i).Set(m)
			}
		}
		if out.IsValid() {
			return out, true
		}
	case reflect.Map:
		var out reflect.Value
		for it := v.MapRange(); it.Next(); {
			if m, changed := maskedValue(it.Value(), mask); changed {
				if !out.IsValid() {
					out = reflect.MakeMapWithSize(v.Type(), v.Len())
					for c := v.MapRange(); c.Next(); {
						out.SetMapIndex(c.Key(), c.Value())
					}
				}
				out.SetMapIndex(it.Key(), m)
			}
		}
		if out.IsValid() {
			return out, true
		}
	}
	return v, false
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
