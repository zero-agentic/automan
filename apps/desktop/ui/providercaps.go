package ui

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/operator"
)

// capsForm is what a model typed in can do, as its gear shows it: the
// boxes as the model is described, the token fields empty for Automan's.
// imagesSaid is whether the person said if it reads pictures.
type capsForm struct {
	reasoning, images *mg.Signal[bool]
	imagesSaid        bool
	levels            map[ai.ThinkingLevel]*mg.Signal[bool] // of operator.ThinkingLevels
	window, out       *mg.Signal[string]
	err               *mg.Signal[string]
}

func newCapsForm() *capsForm {
	f := &capsForm{reasoning: mg.NewSignal(false), images: mg.NewSignal(false), levels: map[ai.ThinkingLevel]*mg.Signal[bool]{},
		window: mg.NewSignal(""), out: mg.NewSignal(""), err: mg.NewSignal("")}
	for _, l := range operator.ThinkingLevels {
		f.levels[l] = mg.NewSignal(false)
	}
	return f
}

// capsValues are what a capsForm holds.
type capsValues struct {
	reasoning, images, imagesSaid bool
	levels                        map[ai.ThinkingLevel]bool
	window, out                   string
}

// capsOf is what the gear's fields start from: m as it is described.
func capsOf(p models.Provider, m models.Model) capsValues {
	info := modelInfo(p, m)
	v := capsValues{reasoning: info.Reasoning, images: ai.ReadsImages(info, nil), levels: map[ai.ThinkingLevel]bool{}}
	have := ai.SupportedThinkingLevels(info)
	if !info.Reasoning {
		have = ai.SupportedThinkingLevels(ai.Model{Reasoning: true})
	}
	for _, l := range operator.ThinkingLevels {
		v.levels[l] = slices.Contains(have, l)
	}
	if c := m.Capabilities; c != nil {
		v.imagesSaid = c.Images != nil
		if c.ContextWindow > 0 {
			v.window = strconv.Itoa(c.ContextWindow)
		}
		if c.MaxTokens > 0 {
			v.out = strconv.Itoa(c.MaxTokens)
		}
	}
	return v
}

// load fills the form from m.
func (f *capsForm) load(p models.Provider, m models.Model) {
	v := capsOf(p, m)
	f.reasoning.Set(v.reasoning)
	f.images.Set(v.images)
	f.imagesSaid = v.imagesSaid
	for l, on := range v.levels {
		f.levels[l].Set(on)
	}
	f.window.Set(v.window)
	f.out.Set(v.out)
	f.err.Set("")
}

// values are what the form holds now.
func (f *capsForm) values() capsValues {
	v := capsValues{reasoning: f.reasoning.Peek(), images: f.images.Peek(), imagesSaid: f.imagesSaid,
		levels: map[ai.ThinkingLevel]bool{}, window: f.window.Peek(), out: f.out.Peek()}
	for l, on := range f.levels {
		v.levels[l] = on.Peek()
	}
	return v
}

// knownInfo is a model as Automan knows it, without the person's word on
// what it can do.
func knownInfo(p models.Provider, m models.Model) ai.Model { return providers.Normalize(p.LLM(m)) }

// gearField is a labelled field of a model's gear with its unit at its
// end; save runs as it loses the focus and on Return.
func gearField(label string, value *mg.Signal[string], placeholder, unit string, save func()) {
	uw := mg.ShapeText(unit, s.FontSize(fsCaption), 0).Width + 2
	mg.Column().Style(s.Gap(4), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		mg.Text(label).Style(caption)
		mg.Row().Style(s.Align(s.Center)).Children(func() {
			in := mg.TextInput(value).Placeholder(placeholder).OnSubmit(save)
			in.OnFocus(func(on bool) {
				if !on {
					save()
				}
			})
			in.Label(label).Style(s.PlaceholderColor(pal.hint), s.Grow(1), s.MinWidth(0), s.PaddingRight(uw+14))
			mg.Text(unit).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.SingleLine(true), s.MarginLeft(-(uw + 8)),
				s.Width(uw), s.TextAlign(s.End))
		})
	})
}

// capsGear is what a model typed in can do: whether it reasons and at
// which levels, whether it reads pictures, and the tokens it reads and
// writes at most, Automan's own as the fields' placeholders.
func (pg *providerPage) capsGear(m models.Model) {
	f := pg.caps
	known := knownInfo(pg.pr.Peek(), m)
	save := func() {
		if err := pg.a.setModelCaps(pg.id, m.ID, f.values()); err != "" {
			f.err.Set(err)
			return
		}
		f.err.Set("")
	}
	mg.Row().Style(s.Gap(sp4), s.Align(s.Center), s.Wrap(true)).Children(func() {
		mg.Checkbox(f.reasoning, locales.ProvidersCapReasoning()).OnChange(save)
		mg.Checkbox(f.images, locales.ProvidersModelPictures()).OnChange(func() {
			f.imagesSaid = true
			save()
		})
	})
	mg.Show(f.reasoning, func() {
		mg.Column().Style(s.Gap(6)).Children(func() {
			mg.Text(locales.ProvidersCapLevels()).Style(caption)
			mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.Wrap(true)).Children(func() {
				on := func() int {
					n := 0
					for _, l := range f.levels {
						if l.Get() {
							n++
						}
					}
					return n
				}
				for _, l := range operator.ThinkingLevels {
					lv := f.levels[l]
					// The last level left cannot be taken away.
					mg.Checkbox(lv, levelName(l)).Disabled(func() bool { return lv.Get() && on() == 1 }).OnChange(save)
				}
			})
		})
	})
	tokens := func(n int) string {
		if n <= 0 {
			return locales.ProvidersCapUnknown()
		}
		return strconv.Itoa(n)
	}
	mg.Row().Style(s.Gap(14)).Children(func() {
		gearField(locales.ProvidersCapWindow(), f.window, tokens(known.ContextWindow), locales.ProvidersCapTokens(), save)
		gearField(locales.ProvidersCapMaxTokens(), f.out, tokens(known.MaxTokens), locales.ProvidersCapTokens(), save)
	})
}

// setModelCaps saves what the gear says a model can do: none when it is
// what Automan knows. An empty token field is Automan's number. It
// returns why it was not saved, "" when it was.
func (a *app) setModelCaps(id, model string, f capsValues) string {
	pr, ok := a.prov.list.Peek().Find(id)
	m, found := pr.Model(model)
	if !ok || !found {
		return ""
	}
	known := knownInfo(pr, m)
	window, ok1 := tokenField(f.window, known.ContextWindow)
	out, ok2 := tokenField(f.out, known.MaxTokens)
	if !ok1 || !ok2 {
		return locales.ProvidersPriceBad()
	}
	caps := &models.Capabilities{Reasoning: f.reasoning, ContextWindow: window, MaxTokens: out}
	if f.imagesSaid {
		images := f.images
		caps.Images = &images
	}
	if f.reasoning {
		caps.Levels = levelMap(known, f.levels)
	}
	same := caps.Reasoning == known.Reasoning && (caps.Images == nil || len(known.Input) > 0 && *caps.Images == readsPictures(known)) &&
		window == known.ContextWindow && out == known.MaxTokens &&
		(!caps.Reasoning || slices.Equal(operator.ThinkingChoices(known), operator.ThinkingChoices(ai.Model{Reasoning: true, ThinkingLevelMap: caps.Levels})))
	if same {
		caps = nil
	}
	if !reflect.DeepEqual(m.Capabilities, caps) {
		a.prov.edit(id, func(pr *models.Provider) {
			if j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model }); j >= 0 {
				pr.Models[j].Capabilities = caps
			}
		})
	}
	return ""
}

// resetModelCaps gives a model typed in back what Automan knows of it.
func (a *app) resetModelCaps(id, model string) {
	pr, ok := a.prov.list.Peek().Find(id)
	if m, found := pr.Model(model); !ok || !found || m.Capabilities == nil {
		return
	}
	a.prov.edit(id, func(pr *models.Provider) {
		if j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model }); j >= 0 {
			pr.Models[j].Capabilities = nil
		}
	})
}

// tokenField is a count of tokens typed in, def when nothing is.
func tokenField(s string, def int) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return def, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}

// levelMap is the level map of a model that offers the levels on of
// operator.ThinkingLevels: Automan's map of it, with the levels the person changed.
// Minimal, which the menu does not offer, goes with low.
func levelMap(known ai.Model, on map[ai.ThinkingLevel]bool) ai.ThinkingLevelMap {
	out := maps.Clone(known.ThinkingLevelMap)
	if out == nil {
		out = ai.ThinkingLevelMap{}
	}
	if !known.Reasoning {
		known = ai.Model{Reasoning: true}
	}
	have := ai.SupportedThinkingLevels(known)
	for _, l := range operator.ThinkingLevels {
		switch {
		case on[l] == slices.Contains(have, l):
		case !on[l]:
			out[l] = nil
		case l == ai.ThinkingXHigh || l == ai.ThinkingMax:
			v := string(l)
			out[l] = &v
		default:
			delete(out, l)
		}
	}
	if !on[ai.ThinkingLow] {
		out[ai.ThinkingMinimal] = nil
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
