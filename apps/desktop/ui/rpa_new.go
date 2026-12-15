// The New flow dialog: a box to say what the flow does, examples, the
// recent ended phone conversations, and a blank flow (docs/rpa/new-dialog.md).

package ui

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaNewSheet renders the modal dialog that creates a flow: generated from
// what the box says or from a conversation, saved and opened in the
// editor, or blank. Stop cancels the generation and keeps the words.
func (a *app) rpaNewSheet() {
	sheet(a.rpa.newOpen, func() {
		desc := mg.NewSignal("")
		busy := mg.NewSignal(false)
		errText := mg.NewSignal("")
		var area *mg.TextAreaElement
		// cancel ends the running generation and run numbers it, so that
		// one stopped does not answer after another started.
		var cancel context.CancelFunc
		run := 0
		stop := func() {
			if cancel != nil {
				cancel()
				cancel = nil
			}
			run++
			busy.Set(false)
		}
		mg.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
			run++
		})

		startGen := func(req operator.FlowGenRequest) {
			if busy.Peek() {
				return
			}
			gen, ok := a.opt.Pilot.(PilotFlowGen)
			if !ok {
				errText.Set(a.errorText(operator.ErrNoModel))
				return
			}
			cfg := a.pilotConfig()
			if cfg.NoModel() {
				a.rpa.newOpen.Set(false)
				a.openAskSettings()
				return
			}
			errText.Set("")
			busy.Set(true)
			run++
			mine := run
			ctx, c := context.WithCancel(a.ctx)
			cancel = c
			a.async.Go(func() {
				defer c()
				flow, err := gen.GenerateFlow(ctx, cfg, req)
				a.post(func() {
					if mine != run {
						return
					}
					cancel = nil
					busy.Set(false)
					if err != nil {
						errText.Set(a.errorText(err))
						return
					}
					st := a.rpaStore()
					if st == nil {
						return
					}
					flow.ID = ""
					flow.Name = a.uniqueFlowCopyName(flow.Name)
					saved, serr := st.Save(flow)
					if serr != nil {
						errText.Set(a.errorText(serr))
						return
					}
					a.rpa.newOpen.Set(false)
					a.readFlows()
					a.openFlow(saved.ID, rpaTabSteps)
					a.toast(locales.RpaSaved())
				})
			})
		}
		generate := func() {
			if d := strings.TrimSpace(desc.Peek()); d != "" {
				startGen(operator.FlowGenRequest{Description: d})
			}
		}

		createBlank := func() {
			st := a.rpaStore()
			if st == nil {
				return
			}
			saved, err := st.Save(spec.Flow{
				Version: spec.Version,
				Name:    a.uniqueFlowCopyName(locales.RpaUntitled()),
				Guards:  spec.Guard{DenyBlindTap: true},
				Steps: []spec.Step{{
					ID:       "step-1",
					Title:    locales.RpaSectionSteps() + " 1",
					Kind:     spec.KindAgent,
					MaxSteps: 8,
					Timeout:  60 * time.Second,
					Agent:    &spec.Agent{},
				}},
			})
			if err != nil {
				errText.Set(a.errorText(err))
				return
			}
			a.rpa.newOpen.Set(false)
			a.readFlows()
			a.openFlow(saved.ID, rpaTabSteps)
			a.rpa.sel.Set(rpaLineOf(saved, spec.At(spec.SectionSteps).AtStep(0).AtField("agent.goal")))
		}

		var recent []operator.Status
		for _, c := range a.opt.Pilot.Conversations(true) {
			if !c.Running() && strings.TrimSpace(c.Task) != "" {
				recent = append(recent, c)
				if len(recent) == rpaNewRecentMax {
					break
				}
			}
		}
		now := time.Now()
		idle := func() bool { return !busy.Get() }

		mg.Column().Style(s.Width(rpaNewW)).Children(func() {
			mg.Row().Style(s.Align(s.Center), s.Gap(sp3)).Children(func() {
				mg.Text(locales.RpaNewTitle()).Style(titleText, s.Grow(1)).Role(mg.RoleHeading)
				iconButton(icX, locales.SettingsCancel(), "", false).OnClick(func() { a.rpa.newOpen.Set(false) })
			})

			mg.Column().Style(rpaNewBox).Children(func() {
				mg.DynamicOn(busy.Get, func(on bool) {
					if on {
						mg.Row().Style(rpaNewArea, s.Gap(sp2), s.Align(s.Start)).Role(mg.RoleStatus).Children(func() {
							mg.Spinner().Style(s.Size(iconBody), s.MarginTop(2))
							mg.Text(locales.RpaGenerating()).Style(s.FontSize(fsBody), s.LineHeight(1.5), s.TextColor(pal.ink2))
						})
						return
					}
					area = mg.TextArea(desc).Lines(3, 8).Placeholder(locales.RpaNewPlaceholder()).OnSubmit(generate)
					area.Label(locales.RpaNewTitle()).Style(composerText, rpaNewArea).AutoFocus()
				})
				mg.Row().Style(s.Align(s.Center), s.Gap(sp2), s.Padding(sp1, sp1, 0, sp1)).Children(func() {
					mg.Show(idle, func() {
						mg.Text(mg.ShortcutText(mg.Cmd, mg.KeyEnter)).Style(rpaNewKey)
					})
					mg.Spacer()
					mg.DynamicOn(busy.Get, func(on bool) {
						if on {
							button(locales.TasksStop(), btnOpt{small: true}).OnClick(stop)
							return
						}
						button(locales.RpaGenerate(), btnOpt{small: true, kind: btnPrimary, icon: icSparkle}).
							Disabled(func() bool { return strings.TrimSpace(desc.Get()) == "" }).OnClick(generate)
					})
				})
			})
			mg.Show(func() bool { return errText.Get() != "" }, func() {
				mg.Text(errText).Style(redLine, s.MarginTop(sp2)).Role(mg.RoleStatus).Selectable()
			})

			mg.Show(idle, func() {
				mg.Row().Style(s.Gap(sp2), s.Wrap(true), s.MarginTop(sp3)).Children(func() {
					for _, ex := range []string{locales.RpaNewExample1(), locales.RpaNewExample2(), locales.RpaNewExample3()} {
						mg.ButtonBase().Label(ex).Style(rpaNewChip).OnClick(func() {
							desc.Set(ex)
							if area != nil {
								area.Focus()
								n := utf8.RuneCountInString(ex)
								area.SetTextSelection(n, n)
							}
						}).Children(func() { mg.Text(ex).Style(s.NoWrap(true)) })
					}
				})
				if len(recent) > 0 {
					mg.Column().Style(s.MarginTop(sp5)).Children(func() {
						sectionLabel(locales.RpaNewRecent())
						mg.Column().Style(s.Gap(2), s.Margin(0, -sp3)).Children(func() {
							for _, c := range recent {
								mg.ButtonBase().Label(c.Task).Style(rpaNewConv).
									OnClick(func() { startGen(operator.FlowGenRequest{ConversationID: c.ID}) }).Children(func() {
									mg.Text(oneLinePreview(c.Task, 80)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(pal.ink))
									mg.Text(a.phoneName(c.Device)+" · "+startedLabel(c.Ended, now)).Style(caption, s.TextColor(pal.ink3), s.NoWrap(true))
								})
							}
						})
					})
				}
				mg.Row().Style(rpaNewFoot).Children(func() {
					button(locales.RpaNewBlank(), btnOpt{small: true, kind: btnQuiet, icon: icPlus}).
						Style(s.Margin(0, 0, 0, -smallButtonPadX)).OnClick(createBlank)
				})
			})
		})
	})
}

// The New flow dialog's measures: its content's width, which with the
// sheet's padding makes it 580 wide, and the most recent conversations
// it lists.
const (
	rpaNewW         = 580 - 2*sp6
	rpaNewRecentMax = 5
)

var (
	rpaNewBox = s.Of(s.MarginTop(sp4), s.Padding(sp2, sp2, sp3, sp2), s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line2),
		s.Background(pal.panel), mg.Animate(&mg.Transition{Colors: true, Shadow: true, Animation: mg.Animation{Duration: motionQuick}}),
		s.FocusWithin(composerFocus))
	// rpaNewArea is as high as the box's three lines, generating or not.
	rpaNewArea = s.Of(s.Width(s.Fill), s.MinHeight(3*21+2*sp1), s.Padding(sp1))
	rpaNewKey  = s.Of(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Padding(0, sp1), s.Radius(4),
		s.BorderWidth(1), s.BorderColor(pal.line))
	rpaNewChip = s.Of(s.Height(24), s.Padding(0, 10), s.Radius(999), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.panel),
		s.FontSize(fsCaption), s.TextColor(pal.ink2), s.Align(s.Center), fade,
		s.Hover(s.BorderColor(pal.line2), s.TextColor(pal.ink)), s.Pressed(s.Background(pal.bg3)))
	rpaNewConv = s.Of(s.Width(s.Fill), s.Height(36), s.Padding(0, sp3), s.Gap(sp3), s.Radius(rControl), s.Justify(s.Start), s.Align(s.Center),
		s.FontSize(fsBody), s.Background(s.Transparent), fade, s.Hover(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
	rpaNewFoot = s.Of(s.MarginTop(sp4), s.PaddingTop(sp3), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line), s.Align(s.Center))
)

// oneLinePreview is s on one line, cut to maxLen runes.
func oneLinePreview(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
