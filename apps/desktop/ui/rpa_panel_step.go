// The property panels of a step and what is under its header: its goal,
// message or action, and its checks.

package ui

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaStepLabel is a step's title, or its kind's name.
func rpaStepLabel(st spec.Step) string { return nonEmpty(st.Title, rpaKindName(st.Kind)) }

// rpaStepPlace is where a step is: Step 2, or Cleanup 1.
func rpaStepPlace(r spec.Ref) string {
	if r.Section == spec.SectionTeardown {
		return locales.RpaCleanupN(r.Step + 1)
	}
	return locales.RpaStepN(r.Step + 1)
}

// stepOf reads the step at r off a flow, and upd edits it.
func stepOf(r spec.Ref) (get func(spec.Flow) spec.Step, upd func(spec.Flow, func(*spec.Step)) spec.Flow) {
	get = func(f spec.Flow) spec.Step {
		if st := rpaStepAt(f, r); st != nil {
			return *st
		}
		return spec.Step{}
	}
	upd = func(f spec.Flow, fn func(*spec.Step)) spec.Flow { return edit.UpdateStep(f, r, fn) }
	return get, upd
}

func (ed *rpaEditor) stepPanel(r spec.Ref) {
	f := ed.flow.Peek()
	st := *rpaStepAt(f, r)
	get, upd := stepOf(r)
	main := r.Section == spec.SectionSteps
	rpaPanelHead(rpaKindIcon(st.Kind), st.Kind == spec.KindAgent, rpaStepPlace(r)+" · "+rpaKindName(st.Kind), func() {
		ref := r.AtField("title")
		sig := ed.text(ref, func(f spec.Flow) string { return get(f).Title },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(st *spec.Step) { st.Title = v }) })
		in := mg.TextInputBase(sig).Placeholder(rpaKindName(st.Kind))
		in.Label(locales.RpaFieldTitle())
		in.Style(rpaTitleInput)
		in.OnFocus(func(on bool) {
			if !on {
				ed.hist.Settle()
			}
		})
		ed.fields[ref.String()] = in.Element
	})
	rpaPanelBody(func() {
		rpaSection("", true, func() {
			sets := []string{""}
			for _, d := range ed.a.datasets.Peek().List {
				sets = append(sets, d.ID)
			}
			choice(ed, r.AtField("dataset"), locales.RpaFieldDataset(), sets, ed.datasetName,
				func(f spec.Flow) string { return get(f).Dataset },
				func(f spec.Flow, v string) spec.Flow { return upd(f, func(st *spec.Step) { st.Dataset = v }) })
			if st.Kind == spec.KindBatch {
				choice(ed, r.AtField("on_batch_mismatch"), locales.RpaFieldMismatch(),
					[]string{spec.MismatchAgentFallback, spec.MismatchFail, spec.MismatchHandoff}, rpaMismatchName,
					func(f spec.Flow) string { return get(f).EffectiveBatchMismatch() },
					func(f spec.Flow, v string) spec.Flow { return upd(f, func(st *spec.Step) { st.OnBatchMismatch = v }) })
			}
			if main {
				ed.switchRow(r.AtField("sensitive"), locales.RpaSensitive(), func(f spec.Flow) bool { return get(f).Sensitive },
					func(f spec.Flow, v bool) spec.Flow { return upd(f, func(st *spec.Step) { st.Sensitive = v }) })
			}
		})
		rpaSection(locales.RpaSecGuards(), false, func() {
			ed.tokens(r.AtField("guards.apps"), locales.RpaFieldApps(), locales.RpaAnyApp(), nil,
				func(f spec.Flow) []string { return get(f).Guards.Apps },
				func(f spec.Flow, v []string) spec.Flow { return upd(f, func(st *spec.Step) { st.Guards.Apps = v }) })
			ed.tokens(r.AtField("guards.deny_labels"), locales.RpaFieldDeny(), locales.RpaRuleAddPlaceholder(), f.Guards.DenyLabels,
				func(f spec.Flow) []string { return get(f).Guards.DenyLabels },
				func(f spec.Flow, v []string) spec.Flow {
					return upd(f, func(st *spec.Step) { st.Guards.DenyLabels = v })
				})
			ed.tokens(r.AtField("guards.ask_labels"), locales.RpaFieldAsk(), locales.RpaRuleAddPlaceholder(), f.Guards.AskLabels,
				func(f spec.Flow) []string { return get(f).Guards.AskLabels },
				func(f spec.Flow, v []string) spec.Flow {
					return upd(f, func(st *spec.Step) { st.Guards.AskLabels = v })
				})
			ed.switchRow(r.AtField("guards.deny_blind_tap"), locales.RpaRuleBlindTap(), func(f spec.Flow) bool { return get(f).Guards.DenyBlindTap },
				func(f spec.Flow, v bool) spec.Flow { return upd(f, func(st *spec.Step) { st.Guards.DenyBlindTap = v }) })
		})
		rpaSection(locales.RpaSecPrecheck(), false, func() {
			ed.checkRows(rpaPrecheckKinds, func(k int, field string) spec.Ref { return r.AtField(fmt.Sprintf("precheck[%d].%s", k, field)) },
				func(f spec.Flow) []spec.Check { return get(f).Precheck },
				func(f spec.Flow, fn func(*[]spec.Check)) spec.Flow {
					return upd(f, func(st *spec.Step) { fn(&st.Precheck) })
				})
		})
		rpaSection(locales.RpaSecFailure(), false, func() {
			fails := []string{spec.OnFailureTeardown, spec.OnFailureHandoff, spec.OnFailureContinue}
			dflt := spec.OnFailureTeardown
			if !main {
				fails, dflt = []string{spec.OnFailureContinue, spec.OnFailureHandoff}, spec.OnFailureContinue
			}
			choice(ed, r.AtField("on_failure"), locales.RpaFieldOnFailure(), fails, rpaFailureName,
				func(f spec.Flow) string { return nonEmpty(get(f).OnFailure, dflt) },
				func(f spec.Flow, v string) spec.Flow { return upd(f, func(st *spec.Step) { st.OnFailure = v }) })
			mg.Row().Style(s.Gap(10)).Children(func() {
				mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					ed.number(r.AtField("retries"), locales.RpaFieldRetries(), locales.RpaUnitTimes(), "0", func(f spec.Flow) int { return get(f).Retries },
						func(f spec.Flow, n int) spec.Flow { return upd(f, func(st *spec.Step) { st.Retries = n }) })
				})
				mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					ed.seconds(r.AtField("timeout"), locales.RpaFieldTimeLimit(), "", func(f spec.Flow) time.Duration { return get(f).Timeout },
						func(f spec.Flow, d time.Duration) spec.Flow { return upd(f, func(st *spec.Step) { st.Timeout = d }) })
				})
			})
		})
	})
}

// datasetName is a dataset as a step's choice says it: its name and rows.
func (ed *rpaEditor) datasetName(id string) string {
	if id == "" {
		return locales.RpaNewDatasetNone()
	}
	for _, d := range ed.a.datasets.Peek().List {
		if d.ID == id {
			return locales.SendDataRows(d.Name, d.Rows)
		}
	}
	return id
}

// payloadPanel is the panel of an agent step's goal, a handoff's message,
// or an action step's call.
func (ed *rpaEditor) payloadPanel(r spec.Ref) {
	f := ed.flow.Peek()
	step := r.AtField("")
	st := *rpaStepAt(f, step)
	get, upd := stepOf(step)
	place := rpaStepLabel(st) + " · " + rpaKindName(st.Kind)
	switch st.Kind {
	case spec.KindAgent:
		rpaPanelHead(rpaIcAI, true, place, rpaPanelTitle(locales.RpaCmdAgent()))
		agent := func(st *spec.Step) *spec.Agent {
			if st.Agent == nil {
				st.Agent = &spec.Agent{}
			}
			return st.Agent
		}
		rpaPanelBody(func() {
			rpaSection("", true, func() {
				sig := ed.text(r, func(f spec.Flow) string {
					if a := get(f).Agent; a != nil {
						return a.Goal
					}
					return ""
				}, func(f spec.Flow, v string) spec.Flow { return upd(f, func(st *spec.Step) { agent(st).Goal = v }) })
				ed.varArea(r, locales.RpaFieldGoal(), "", sig, func() *spec.Step { return rpaStepAt(ed.flow.Peek(), step) })
				ed.tokens(step.AtField("agent.outputs"), locales.RpaFieldOutputs(), locales.RpaHintColumn(), nil, func(f spec.Flow) []string {
					if a := get(f).Agent; a != nil {
						return a.Outputs
					}
					return nil
				}, func(f spec.Flow, v []string) spec.Flow { return upd(f, func(st *spec.Step) { agent(st).Outputs = v }) })
				ed.number(step.AtField("max_steps"), locales.RpaFieldMaxSteps(), locales.RpaUnitSteps(), strconv.Itoa(operator.DefaultMaxSteps), func(f spec.Flow) int { return get(f).MaxSteps },
					func(f spec.Flow, n int) spec.Flow { return upd(f, func(st *spec.Step) { st.MaxSteps = n }) })
			})
		})
	case spec.KindHandoff:
		rpaPanelHead(rpaIcHand, false, place, rpaPanelTitle(locales.RpaLineMessage()))
		rpaPanelBody(func() {
			rpaSection("", true, func() {
				sig := ed.text(r, func(f spec.Flow) string {
					if h := get(f).Handoff; h != nil {
						return h.Message
					}
					return ""
				}, func(f spec.Flow, v string) spec.Flow {
					return upd(f, func(st *spec.Step) { st.Handoff = &spec.Handoff{Message: v} })
				})
				ed.varArea(r, locales.RpaFieldMessage(), "", sig, func() *spec.Step { return rpaStepAt(ed.flow.Peek(), step) })
			})
		})
	default:
		rpaPanelHead(rpaIcAction, false, place, rpaPanelTitle(locales.RpaCmdAction()))
		rpaPanelBody(func() {
			rpaSection("", true, func() { ed.deviceFields(r, get, upd) })
		})
	}
}

// verifyPanel is the panel of a step's check.
func (ed *rpaEditor) verifyPanel(r spec.Ref) {
	f := ed.flow.Peek()
	st := *rpaStepAt(f, r)
	c := st.Verify[r.Check]
	rpaPanelHead(rpaCheckIcon(c.Kind), false, rpaStepLabel(st)+" · "+locales.RpaKindVerify(), rpaPanelTitle(locales.RpaKindVerify()))
	get := func(f spec.Flow) spec.Check {
		if st := rpaStepAt(f, r); st != nil && r.Check < len(st.Verify) {
			return st.Verify[r.Check]
		}
		return spec.Check{}
	}
	upd := func(f spec.Flow, fn func(*spec.Check)) spec.Flow { return edit.UpdateCheck(f, r, fn) }
	rpaPanelBody(func() {
		rpaSection("", true, func() {
			choice(ed, r.AtField("kind"), locales.RpaFieldCheck(), rpaLibraryChecks, rpaCheckKindLabel,
				func(f spec.Flow) spec.CheckKind { return get(f).Kind },
				func(f spec.Flow, k spec.CheckKind) spec.Flow {
					return upd(f, func(c *spec.Check) { rpaSetCheckKind(c, k) })
				})
			if field, label := rpaCheckField(c.Kind); field != "" {
				rpaField(label, nil, func() { ed.checkValue(r.AtField, c.Kind, "", get, upd) })
			}
			if c.Kind != spec.CheckVisualAssert {
				ed.seconds(r.AtField("timeout"), locales.RpaFieldTimeout(), "0", func(f spec.Flow) time.Duration { return get(f).Timeout },
					func(f spec.Flow, d time.Duration) spec.Flow { return upd(f, func(c *spec.Check) { c.Timeout = d }) })
			}
		})
	})
}

// rpaPrecheckKinds are the checks a preflight or a step's precheck offers.
var rpaPrecheckKinds = []spec.CheckKind{spec.CheckTransportUSB, spec.CheckAppNotInstalled, spec.CheckAppInstalled,
	spec.CheckAppForeground, spec.CheckTextShown, spec.CheckTextNotShown}

// checkRows is a list of checks, each its kind and what it looks for,
// with Add: ref names a row's field, and upd edits the list.
func (ed *rpaEditor) checkRows(kinds []spec.CheckKind, ref func(k int, field string) spec.Ref, get func(spec.Flow) []spec.Check, upd func(spec.Flow, func(*[]spec.Check)) spec.Flow) {
	checks := get(ed.flow.Peek())
	at := func(f spec.Flow, k int) spec.Check {
		if cs := get(f); k < len(cs) {
			return cs[k]
		}
		return spec.Check{}
	}
	for k, c := range checks {
		row := mg.Column().Style(s.Gap(6))
		row.Children(func() {
			mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ks := kinds
				if !slices.Contains(ks, c.Kind) {
					ks = append(slices.Clone(ks), c.Kind)
				}
				kref := ref(k, "kind")
				el := choiceSelect(locales.RpaFieldCheck(), ks, rpaCheckKindLabel, func() spec.CheckKind { return at(ed.flow.Get(), k).Kind }, func(v spec.CheckKind) {
					ed.change(upd(ed.flow.Peek(), func(cs *[]spec.Check) { rpaSetCheckKind(&(*cs)[k], v) }))
				})
				el.Style(rpaSelect, s.Width(132), s.MinWidth(0), s.NoShrink(true))
				ed.register(kref, el)
				if field, _ := rpaCheckField(c.Kind); field != "" {
					ed.checkValue(func(field string) spec.Ref { return ref(k, field) }, c.Kind, "", func(f spec.Flow) spec.Check { return at(f, k) },
						func(f spec.Flow, fn func(*spec.Check)) spec.Flow {
							return upd(f, func(cs *[]spec.Check) { fn(&(*cs)[k]) })
						}).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				} else {
					mg.Spacer()
				}
				rpaRemoveButton(func() {
					ed.change(upd(ed.flow.Peek(), func(cs *[]spec.Check) { *cs = slices.Delete(slices.Clone(*cs), k, k+1) }))
				})
			})
		})
	}
	rpaAddButton(locales.RpaAdd(), func() {
		ed.change(upd(ed.flow.Peek(), func(cs *[]spec.Check) { *cs = append(slices.Clone(*cs), spec.Check{Kind: kinds[0]}) }))
	})
}

// rpaCheckField is the field a check of kind k is filled in by, and its
// label; "" for one that needs none.
func rpaCheckField(k spec.CheckKind) (field, label string) {
	switch k {
	case spec.CheckAppForeground, spec.CheckAppInstalled, spec.CheckAppNotInstalled:
		return "app", locales.RpaFieldApp()
	case spec.CheckVisualAssert:
		return "prompt", locales.RpaFieldPrompt()
	case spec.CheckTransportUSB:
		return "", ""
	}
	return "text", locales.RpaFieldShown()
}

// rpaSetCheckValue sets what a check looks for.
func rpaSetCheckValue(c *spec.Check, v string) {
	switch field, _ := rpaCheckField(c.Kind); field {
	case "app":
		c.App = v
	case "prompt":
		c.Prompt = v
	case "text":
		c.Text = v
	}
}

// rpaSetCheckKind makes c a check of kind k, keeping what it looks for,
// and its other texts while k takes them.
func rpaSetCheckKind(c *spec.Check, k spec.CheckKind) {
	v, anyOf := rpaCheckValue(*c), c.Any
	*c = spec.Check{Kind: k, Timeout: c.Timeout, Role: c.Role, Capture: k == spec.CheckVisualAssert}
	rpaSetCheckValue(c, v)
	if rpaTakesAny(k) {
		c.Any = anyOf
	}
}

// checkValue is the field of what a check of kind k looks for, ref naming
// its fields: the texts of a text check, any one of which it looks for,
// with textHint for a placeholder when not empty; a switch's text; an app;
// or what the AI is to see.
func (ed *rpaEditor) checkValue(ref func(field string) spec.Ref, k spec.CheckKind, textHint string, get func(spec.Flow) spec.Check, upd func(spec.Flow, func(*spec.Check)) spec.Flow) mg.Element {
	field, label := rpaCheckField(k)
	at := ref(field)
	if rpaTakesAny(k) {
		return ed.tokenField(at, label, nonEmpty(textHint, locales.RpaHintScreenText()),
			func(f spec.Flow) []string { c := get(f); return rpaTexts(c.Text, c.Any) },
			func(f spec.Flow, v []string) spec.Flow {
				return upd(f, func(c *spec.Check) { c.Text, c.Any = rpaSplitTexts(v) })
			})
	}
	sig := ed.text(at, func(f spec.Flow) string { return rpaCheckValue(get(f)) },
		func(f spec.Flow, v string) spec.Flow { return upd(f, func(c *spec.Check) { rpaSetCheckValue(c, v) }) })
	marks := func() []mg.TextRange { return rpaVarRanges(sig.Get()) }
	switch field {
	case "app":
		return ed.input(at, label, locales.RpaHintApp(), sig).TextRanges(marks).Element
	case "prompt":
		return ed.area(at, label, "", sig).TextRanges(marks).Element
	}
	return ed.input(at, label, locales.RpaCondSwitchHint(), sig).TextRanges(marks).Element
}

func rpaMismatchName(m string) string {
	switch m {
	case spec.MismatchFail:
		return locales.RpaMismatchFail()
	case spec.MismatchHandoff:
		return locales.RpaCmdHandoff()
	}
	return locales.RpaMismatchAgent()
}

func rpaFailureName(m string) string {
	switch m {
	case spec.OnFailureHandoff:
		return locales.RpaCmdHandoff()
	case spec.OnFailureContinue:
		return locales.RpaFailureContinue()
	}
	return locales.RpaFailureTeardown()
}

var rpaTitleInput = s.Of(s.Width(s.Fill), s.Padding(0, 6), s.Margin(0, 0, 0, -7), s.Radius(rSmall), s.BorderWidth(1), s.BorderColor(s.Transparent),
	s.FontSize(fsHeadline), s.FontWeight(fwSemibold), s.LineHeight(1.45), fade,
	s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg), s.BorderColor(pal.accent)))
