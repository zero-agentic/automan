// The property panels of the flow itself: the trigger, the checks before
// start, the rules, and cleanup.

package ui

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/schedule"
)

// updFlow edits the flow's own fields.
func updFlow(f spec.Flow, fn func(*spec.Flow)) spec.Flow { return edit.UpdateFlow(f, fn) }

func (ed *rpaEditor) triggerPanel() {
	at := spec.At(spec.SectionFlow)
	rpaPanelHead(rpaIcClock, false, locales.RpaLineTrigger(), rpaPanelTitle(locales.RpaTriggerTitle()))
	rpaPanelBody(func() {
		first := true
		if ed.a.opt.Schedules != nil {
			mg.Show(ed.a.schedOn, func() {
				rpaSection("", true, ed.schedule)
			})
			first = false
		}
		rpaSection(locales.RpaSecPhones(), first, func() {
			segments(ed, at.AtField("platform"), locales.RpaNewPlatform(), []string{"", "ios", "android"},
				[]string{locales.RpaPlatformAny(), "iOS", "Android"},
				func(f spec.Flow) string { return f.Platform },
				func(f spec.Flow, v string) spec.Flow { return updFlow(f, func(f *spec.Flow) { f.Platform = v }) })
			ed.switchRow(at.AtField("transport"), locales.RpaRuleUSB(), func(f spec.Flow) bool { return f.Transport == "usb_only" },
				func(f spec.Flow, v bool) spec.Flow {
					return updFlow(f, func(f *spec.Flow) {
						f.Transport = ""
						if v {
							f.Transport = "usb_only"
						}
					})
				})
		})
		rpaSection(locales.RpaSecModels(), false, func() {
			name := func(ref string) string { return ed.a.overrideName(ref, locales.RpaModelDefault()) }
			cur := ed.flow.Peek()
			models := func(ref string) []string { return mg.Untrack(func() []string { return ed.a.overrideChoices(ref) }) }
			choice(ed, at.AtField("model"), locales.RpaFieldModel(), models(cur.Model), name,
				func(f spec.Flow) string { return f.Model },
				func(f spec.Flow, v string) spec.Flow { return updFlow(f, func(f *spec.Flow) { f.Model = v }) })
			choice(ed, at.AtField("verifier_model"), locales.RpaFieldVerifierModel(), models(cur.VerifierModel), name,
				func(f spec.Flow) string { return f.VerifierModel },
				func(f spec.Flow, v string) spec.Flow { return updFlow(f, func(f *spec.Flow) { f.VerifierModel = v }) })
		})
	})
}

// schedule is when the flow runs by itself: by hand, or on a schedule,
// which the schedules store keeps rather than the flow.
func (ed *rpaEditor) schedule() {
	a := ed.a
	on := func() bool {
		sc, ok := a.rpaSchedule(ed.id)
		return ok && !sc.Paused
	}
	idx := mg.NewSignal(0)
	mg.Watch(on, func(v, _ bool) {
		if v {
			idx.Set(1)
		} else {
			idx.Set(0)
		}
	})
	mg.Watch(idx.Get, func(v, _ int) {
		if (v == 1) != on() {
			a.toggleFlowSchedule(ed.id, v == 1)
		}
	})
	rpaField(locales.RpaFieldWhen(), nil, func() {
		rpaSegmented(idx, locales.RpaFieldWhen(), []string{locales.RpaManual(), locales.RpaScheduleOn()})
	})
	mg.Show(on, func() {
		mg.Row().Style(s.Gap(10)).Children(func() {
			mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				rpaField(locales.RpaFieldRepeat(), nil, func() {
					repeats := []string{schedule.Daily, schedule.Weekdays, schedule.Interval}
					choiceSelect(locales.RpaFieldRepeat(), repeats, rpaRepeatName, func() string {
						sc, _ := a.rpaSchedule(ed.id)
						return nonEmpty(sc.Repeat, schedule.Daily)
					}, func(rep string) {
						sc, _ := a.rpaSchedule(ed.id)
						sc.Repeat = rep
						if rep == schedule.Interval && sc.Every == 0 {
							sc.Every = 4
						}
						a.saveFlowSchedule(sc)
					}).Style(rpaSelect)
				})
			})
			mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				rpaField(locales.RpaFieldTime(), nil, func() {
					at := func() string {
						sc, _ := a.rpaSchedule(ed.id)
						if len(sc.Times) > 0 {
							return sc.Times[0]
						}
						return ""
					}
					t := mg.NewSignal(at())
					mg.Watch(at, func(v, _ string) { t.Set(v) })
					save := func() {
						sc, _ := a.rpaSchedule(ed.id)
						if v := strings.TrimSpace(t.Peek()); v != "" && (len(sc.Times) == 0 || sc.Times[0] != v) {
							sc.Times = []string{v}
							a.saveFlowSchedule(sc)
						}
					}
					in := mg.TextInput(t).Placeholder("09:30").OnSubmit(save)
					in.Label(locales.RpaFieldTime())
					in.Style(rpaInput)
					in.OnFocus(func(on bool) {
						if !on {
							save()
						}
					})
				})
			})
		})
	})
}

func rpaRepeatName(r string) string {
	switch r {
	case schedule.Weekdays:
		return locales.SchedRepeatWeekdays()
	case schedule.Interval:
		return locales.SchedRepeatInterval()
	}
	return locales.SchedRepeatDaily()
}

func (a *app) toggleFlowSchedule(rpaID string, on bool) {
	if a.opt.Schedules == nil {
		return
	}
	sc, exists := a.rpaSchedule(rpaID)
	if !on {
		if exists {
			sc.Paused = true
			a.saveFlowSchedule(sc)
		}
		return
	}
	if !exists {
		sc = schedule.Schedule{Flow: rpaID, Repeat: schedule.Daily, Times: []string{"09:30"}, Mode: policy.ModeRules}
	} else {
		sc.Paused = false
	}
	a.saveFlowSchedule(sc)
}

func (a *app) saveFlowSchedule(sc schedule.Schedule) {
	if a.opt.Schedules == nil {
		return
	}
	if _, err := a.opt.Schedules.Save(sc, time.Now()); err != nil {
		a.toast(a.errorText(err))
		return
	}
	a.readSchedules()
}

func (ed *rpaEditor) preflightPanel() {
	at := spec.At(spec.SectionPreflight)
	rpaPanelHead(rpaIcShield, false, locales.RpaPreflightKind(), rpaPanelTitle(locales.RpaLinePreflight()))
	upd := func(f spec.Flow, fn func(*[]spec.Check)) spec.Flow {
		return updFlow(f, func(f *spec.Flow) {
			if f.Preflight == nil {
				f.Preflight = &spec.Preflight{}
			}
			fn(&f.Preflight.Checks)
		})
	}
	rpaPanelBody(func() {
		rpaSection("", true, func() {
			rpaField(locales.RpaFieldChecks(), nil, func() {
				mg.Column().Style(s.Gap(6)).Children(func() {
					ed.checkRows(rpaPrecheckKinds, func(k int, field string) spec.Ref { return at.AtCheck(k).AtField(field) },
						func(f spec.Flow) []spec.Check {
							if f.Preflight == nil {
								return nil
							}
							return f.Preflight.Checks
						}, upd)
				})
			})
			choice(ed, at.AtField("on_dirty"), locales.RpaOnDirty(), []string{spec.PreflightRunTeardown, spec.PreflightFail},
				func(v string) string {
					if v == spec.PreflightRunTeardown {
						return locales.RpaOnDirtyTeardown()
					}
					return locales.RpaOnDirtySkip()
				},
				func(f spec.Flow) string {
					if f.Preflight != nil && f.Preflight.OnDirty == spec.PreflightRunTeardown {
						return spec.PreflightRunTeardown
					}
					return spec.PreflightFail
				},
				func(f spec.Flow, v string) spec.Flow {
					return updFlow(f, func(f *spec.Flow) {
						if f.Preflight == nil {
							f.Preflight = &spec.Preflight{}
						}
						f.Preflight.OnDirty = v
					})
				})
		})
	})
}

func (ed *rpaEditor) rulesPanel() {
	at := spec.At(spec.SectionFlow)
	rpaPanelHead(rpaIcShield, false, locales.RpaRulesKind(), rpaPanelTitle(locales.RpaRules()))
	rpaPanelBody(func() {
		rpaSection("", true, func() {
			ed.tokens(at.AtField("guards.deny_labels"), locales.RpaFieldDeny(), locales.RpaRuleAddPlaceholder(), nil,
				func(f spec.Flow) []string { return f.Guards.DenyLabels },
				func(f spec.Flow, v []string) spec.Flow {
					return updFlow(f, func(f *spec.Flow) { f.Guards.DenyLabels = v })
				})
			ed.tokens(at.AtField("guards.ask_labels"), locales.RpaFieldAsk(), locales.RpaRuleAddPlaceholder(), nil,
				func(f spec.Flow) []string { return f.Guards.AskLabels },
				func(f spec.Flow, v []string) spec.Flow {
					return updFlow(f, func(f *spec.Flow) { f.Guards.AskLabels = v })
				})
			ed.tokens(at.AtField("guards.apps"), locales.RpaFieldApps(), locales.RpaAnyApp(), nil,
				func(f spec.Flow) []string { return f.Guards.Apps },
				func(f spec.Flow, v []string) spec.Flow { return updFlow(f, func(f *spec.Flow) { f.Guards.Apps = v }) })
			ed.switchRow(at.AtField("guards.deny_blind_tap"), locales.RpaRuleBlindTap(), func(f spec.Flow) bool { return f.Guards.DenyBlindTap },
				func(f spec.Flow, v bool) spec.Flow {
					return updFlow(f, func(f *spec.Flow) { f.Guards.DenyBlindTap = v })
				})
		})
		rpaSection(locales.RpaSecPopups(), false, ed.popups)
	})
}

// popups are the popup rules: each a name, the text it shows, what to do,
// and the button to tap.
func (ed *rpaEditor) popups() {
	pop := func(f spec.Flow, i int) spec.Popup {
		if i < len(f.Popups) {
			return f.Popups[i]
		}
		return spec.Popup{}
	}
	upd := func(f spec.Flow, i int, fn func(*spec.Popup)) spec.Flow {
		return updFlow(f, func(f *spec.Flow) {
			if i < len(f.Popups) {
				fn(&f.Popups[i])
			}
		})
	}
	for i, p := range ed.flow.Peek().Popups {
		r := spec.At(spec.SectionPopups).AtStep(i)
		mg.Column().Style(rpaPopupCard).Children(func() {
			mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ref := r.AtField("name")
				sig := ed.text(ref, func(f spec.Flow) string { return pop(f, i).Name },
					func(f spec.Flow, v string) spec.Flow { return upd(f, i, func(p *spec.Popup) { p.Name = v }) })
				ed.input(ref, locales.RpaFieldPopupName(), locales.RpaFieldPopupName(), sig).Style(s.Grow(1), s.Basis(0))
				rpaRemoveButton(func() {
					ed.change(updFlow(ed.flow.Peek(), func(f *spec.Flow) { f.Popups = slices.Delete(slices.Clone(f.Popups), i, i+1) }))
				})
			})
			mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				kinds := rpaLibraryChecks
				if !slices.Contains(kinds, p.When.Kind) {
					kinds = append(slices.Clone(kinds), p.When.Kind)
				}
				el := choiceSelect(locales.RpaFieldCheck(), kinds, rpaCheckKindLabel, func() spec.CheckKind { return pop(ed.flow.Get(), i).When.Kind },
					func(k spec.CheckKind) {
						ed.change(upd(ed.flow.Peek(), i, func(p *spec.Popup) { rpaSetCheckKind(&p.When, k) }))
					})
				el.Style(rpaSelect, s.Width(132), s.NoShrink(true))
				ed.register(r.AtField("when.kind"), el)
				if field, _ := rpaCheckField(p.When.Kind); field != "" {
					ed.checkValue(func(field string) spec.Ref { return r.AtField("when." + field) }, p.When.Kind, locales.RpaFieldPopupWhen(),
						func(f spec.Flow) spec.Check { return pop(f, i).When },
						func(f spec.Flow, fn func(*spec.Check)) spec.Flow {
							return upd(f, i, func(p *spec.Popup) { fn(&p.When) })
						},
					).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				}
			})
			mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				el := choiceSelect(locales.RpaFieldPopupAction(), []string{spec.PopupTapLabel, spec.PopupHandoff, spec.PopupFailFast}, rpaPopupActionName,
					func() string { return pop(ed.flow.Get(), i).Action },
					func(v string) { ed.change(upd(ed.flow.Peek(), i, func(p *spec.Popup) { p.Action = v })) })
				el.Style(rpaSelect, s.Width(132), s.NoShrink(true))
				ed.register(r.AtField("action"), el)
				if p.Action == spec.PopupTapLabel {
					ref := r.AtField("target")
					sig := ed.text(ref, func(f spec.Flow) string { return pop(f, i).Target },
						func(f spec.Flow, v string) spec.Flow { return upd(f, i, func(p *spec.Popup) { p.Target = v }) })
					ed.input(ref, locales.RpaFieldPopupTarget(), locales.RpaFieldPopupTarget(), sig).Style(s.Grow(1), s.Basis(0))
				}
			})
			// A tapped popup says nothing: only a handoff or a failure
			// gives its reason.
			if p.Action != spec.PopupTapLabel {
				ref := r.AtField("reason")
				sig := ed.text(ref, func(f spec.Flow) string { return pop(f, i).Reason },
					func(f spec.Flow, v string) spec.Flow { return upd(f, i, func(p *spec.Popup) { p.Reason = v }) })
				ed.input(ref, locales.RpaFieldPopupReason(), locales.RpaFieldPopupReason(), sig)
			}
		})
	}
	rpaAddButton(locales.RpaAdd(), func() {
		ed.change(updFlow(ed.flow.Peek(), func(f *spec.Flow) {
			f.Popups = append(slices.Clone(f.Popups), spec.Popup{When: spec.Check{Kind: spec.CheckTextShown}, Action: spec.PopupTapLabel})
		}))
	})
}

func rpaPopupActionName(a string) string {
	switch a {
	case spec.PopupHandoff:
		return locales.RpaCmdHandoff()
	case spec.PopupFailFast:
		return locales.RpaMismatchFail()
	}
	return locales.RpaPopupTap()
}

func (ed *rpaEditor) teardownPanel() {
	rpaPanelHead(rpaIcBroom, false, locales.RpaTeardownNote(), rpaPanelTitle(locales.RpaLineTeardown()))
}

var rpaPopupCard = s.Of(s.Gap(6), s.Padding(10), s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg2))
