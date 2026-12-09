package ui

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
)

// capsForm is what a model typed in can do, as its gear shows it: the
// boxes as the model is described, the token fields empty for Automan's.
// imagesSaid is whether the person said if it reads pictures.
type capsForm struct {
	reasoning, images, imagesSaid bool
	levels                        map[ai.ThinkingLevel]bool // of reasonLevels
	window, out                   string
	err                           string
}

// capsFormOf starts the gear's fields from m as it is described.
func capsFormOf(p models.Provider, m models.Model) capsForm {
	info := modelInfo(p, m)
	f := capsForm{reasoning: info.Reasoning, images: ai.ReadsImages(info, nil), levels: map[ai.ThinkingLevel]bool{}}
	have := ai.SupportedThinkingLevels(info)
	if !info.Reasoning {
		have = ai.SupportedThinkingLevels(ai.Model{Reasoning: true})
	}
	for _, l := range reasonLevels {
		f.levels[l] = slices.Contains(have, l)
	}
	if c := m.Capabilities; c != nil {
		f.imagesSaid = c.Images != nil
		if c.ContextWindow > 0 {
			f.window = strconv.Itoa(c.ContextWindow)
		}
		if c.MaxTokens > 0 {
			f.out = strconv.Itoa(c.MaxTokens)
		}
	}
	return f
}

// knownInfo is a model as Automan knows it, without the person's word on
// what it can do.
func knownInfo(p models.Provider, m models.Model) ai.Model { return providers.Normalize(p.LLM(m)) }

// gearField is a labelled field of a model's gear with its unit at its
// end; it reports when what is typed should be saved.
func gearField(c *mg.Context, key, label string, value *string, placeholder, unit string) bool {
	p := pal(c)
	uw, _ := c.MeasureText(0, mg.Span{Text: unit, Size: fsCaption})
	uw += 2
	saved := false
	mg.Column(c).Gap(4).Grow(1).Basis(0).MinWidth(0).Children(func() {
		mg.Text(c, label).FontSize(fsCaption).TextColor(p.ink2)
		mg.Row(c).AlignItems(mg.Center).Children(func() {
			e := mg.TextInput(c.Key(key), value).Label(label).Placeholder(placeholder).PlaceholderColor(p.hint).Grow(1).MinWidth(0).PaddingEnd(uw + 14)
			saved = e.Submitted() || e.FocusLeft()
			mg.Text(c, unit).FontSize(fsCaption).TextColor(p.ink3).SingleLine().Margin(0, 0, 0, -(uw + 8)).Width(uw).TextAlign(mg.End)
		})
	})
	return saved
}

// modelCapsGear is what a model typed in can do: whether it reasons and
// at which levels, whether it reads pictures, and the tokens it reads and
// writes at most, Automan's own as the fields' placeholders.
func (a *app) modelCapsGear(c *mg.Context, pr models.Provider, m models.Model) {
	p := pal(c)
	f := &a.prov.caps
	known := knownInfo(pr, m)
	save := func() { a.setModelCaps(pr.ID, m.ID) }
	mg.Row(c).Gap(sp4).AlignItems(mg.Center).Wrap().Children(func() {
		if mg.Checkbox(c.Key("cap-reason-"+m.ID), &f.reasoning, locales.ProvidersCapReasoning()).Changed() {
			save()
		}
		if mg.Checkbox(c.Key("cap-images-"+m.ID), &f.images, locales.ProvidersModelPictures()).Changed() {
			f.imagesSaid = true
			save()
		}
	})
	if f.reasoning {
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.ProvidersCapLevels()).FontSize(fsCaption).TextColor(p.ink2)
			mg.Row(c).Gap(sp3).AlignItems(mg.Center).Wrap().Children(func() {
				n := 0
				for _, on := range f.levels {
					if on {
						n++
					}
				}
				for _, l := range reasonLevels {
					on := f.levels[l]
					if mg.Checkbox(c.Key("cap-level-"+string(l)+"-"+m.ID), &on, levelName(l)).Disabled(on && n == 1).Changed() {
						f.levels[l] = on
						save()
					}
				}
			})
		})
	}
	tokens := func(n int) string {
		if n <= 0 {
			return locales.ProvidersCapUnknown()
		}
		return strconv.Itoa(n)
	}
	mg.Row(c).Gap(14).Children(func() {
		if gearField(c, "cap-window-"+m.ID, locales.ProvidersCapWindow(), &f.window, tokens(known.ContextWindow), locales.ProvidersCapTokens()) {
			save()
		}
		if gearField(c, "cap-out-"+m.ID, locales.ProvidersCapMaxTokens(), &f.out, tokens(known.MaxTokens), locales.ProvidersCapTokens()) {
			save()
		}
	})
}

// setModelCaps saves what the gear says a model can do: none when it is
// what Automan knows. An empty token field is Automan's number.
func (a *app) setModelCaps(id, model string) {
	st := &a.prov
	f := &st.caps
	i := st.find(id)
	if i < 0 {
		return
	}
	pr := &st.list[i]
	j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
	if j < 0 {
		return
	}
	known := knownInfo(*pr, pr.Models[j])
	window, ok1 := tokenField(f.window, known.ContextWindow)
	out, ok2 := tokenField(f.out, known.MaxTokens)
	if !ok1 || !ok2 {
		f.err = locales.ProvidersPriceBad()
		return
	}
	f.err = ""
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
		(!caps.Reasoning || slices.Equal(reasonChoices(known), reasonChoices(ai.Model{Reasoning: true, ThinkingLevelMap: caps.Levels})))
	if same {
		caps = nil
	}
	if reflect.DeepEqual(pr.Models[j].Capabilities, caps) {
		return
	}
	pr.Models[j].Capabilities = caps
	a.saveProviders()
}

// resetModelCaps gives a model typed in back what Automan knows of it.
func (a *app) resetModelCaps(id, model string) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	pr := &st.list[i]
	j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
	if j < 0 || pr.Models[j].Capabilities == nil {
		return
	}
	pr.Models[j].Capabilities = nil
	st.caps = capsFormOf(*pr, pr.Models[j])
	a.saveProviders()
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
// reasonLevels: Automan's map of it, with the levels the person changed.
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
	for _, l := range reasonLevels {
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
