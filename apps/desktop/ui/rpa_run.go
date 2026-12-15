// Running a flow: the run panel, the run matrix, and its evidence.

package ui

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaRunPanelState holds the live form state of the slide-over Run Panel.
type rpaRunPanelState struct {
	flow spec.Flow
	// vars are where the flow's variables take their values.
	vars        []rpaRunVar
	phones      *mg.Set[string]
	datasetID   *mg.Signal[string]
	trial       *mg.Signal[bool]
	concurrency *mg.Signal[string]
	retry       *mg.Signal[int]
	mode        *mg.Signal[policy.Mode]
	costLimit   *mg.Signal[string]
	starting    *mg.Signal[bool]
	err         *mg.Signal[string]
}

// rpaIsUSB reports whether a device is currently connected over USB.
func rpaIsUSB(d gateway.DeviceView) bool {
	return strings.EqualFold(strings.TrimSpace(d.Info.Connection), "usb")
}

// rpaQuarantinedIn finds a live job of rpaID that currently quarantines deviceID.
func (a *app) rpaQuarantinedIn(rpaID, deviceID string) (jobID, reason string) {
	for _, j := range a.jobs.list.Get() {
		if rpaID != "" && jobFlowID(j) != rpaID {
			continue
		}
		if why := j.QuarantineReason(deviceID); why != "" {
			return j.ID, why
		}
	}
	return "", ""
}

// openFlowRunPanel opens the right-docked Run Panel for flow.
func (a *app) openFlowRunPanel(flow spec.Flow, trial bool) {
	a.rpa.yamlOpen.Set(false)
	a.readDatasets()

	list := a.datasets.Peek().List
	names := flow.Vars(rpaStepColumns(list, flow))
	st := &rpaRunPanelState{
		flow:        flow.Clone(),
		vars:        rpaRunVars(names),
		phones:      mg.NewSet[string](),
		datasetID:   mg.NewSignal(""),
		trial:       mg.NewSignal(trial),
		concurrency: mg.NewSignal(""),
		retry:       mg.NewSignal(0),
		mode:        mg.NewSignal[policy.Mode](""),
		costLimit:   mg.NewSignal(""),
		starting:    mg.NewSignal(false),
		err:         mg.NewSignal(""),
	}

	// Pre-select all eligible online phones.
	usbOnly := strings.EqualFold(strings.TrimSpace(flow.Transport), "usb_only")
	for _, d := range a.devices.Peek() {
		if d.Status == gateway.DeviceOffline {
			continue
		}
		if usbOnly && !rpaIsUSB(d) {
			continue
		}
		if qJob := mg.Untrack(func() string { id, _ := a.rpaQuarantinedIn(flow.ID, d.Info.ID); return id }); qJob != "" {
			continue
		}
		st.phones.Add(d.Info.ID)
	}

	// A dataset with a column for each variable gives them their values.
	if len(names) > 0 {
		id := rpaDatasetFor(names, list)
		st.datasetID.Set(id)
		for _, d := range list {
			if d.ID == id {
				for _, v := range st.vars {
					v.pick(d.Columns)
				}
			}
		}
	}

	a.rpa.runPanel.Set(st)
}

func rpaIsSecretColumn(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range []string{"pass", "pwd", "secret", "token", "otp", "code", "key", "密码", "口令", "验证码", "密钥"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// rpaRunPanelOverlay renders the right-docked Run Panel when open: a
// dialog, which keeps the pointer and the keyboard, and closes on a press
// outside it or Escape, unless a run is starting.
func (a *app) rpaRunPanelOverlay() {
	open := mg.NewSignal(false)
	mg.Watch(func() bool { return a.rpa.runPanel.Get() != nil }, func(v, _ bool) { open.Set(v) })
	mg.Watch(open.Get, func(v, _ bool) {
		st := a.rpa.runPanel.Peek()
		switch {
		case v || st == nil:
		case st.starting.Peek():
			open.Set(true)
		default:
			a.rpa.runPanel.Set(nil)
		}
	})
	mg.DialogBase(open, func(back, panel mg.Element) {
		st := a.rpa.runPanel.Peek()
		closePanel := func() { open.Set(false) }
		back.Style(s.Align(s.End), s.Background(s.RGBA(0, 0, 0, 0.2)))
		panel.Style(
			s.Height(s.Fill), s.Width(460),
			s.Background(pal.panel), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line),
			s.Shadow(s.BoxShadow{X: -12, Blur: 32, Color: pal.shadowHi}),
			cardIn,
		)
		// Header.
		mg.Row().Style(s.Padding(sp3, sp4), s.Align(s.Center), s.Gap(sp2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), s.NoShrink(true)).Children(func() {
			mg.Text(func() string {
				if st.trial.Get() {
					return locales.RpaTrialPanelTitle(st.flow.Name)
				}
				return locales.RpaRunPanelTitle(st.flow.Name)
			}).Style(headline, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			iconButton(icX, locales.ActivityPanelClose(), "", false).OnClick(closePanel)
		})

		// Body.
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			mg.Column().Style(s.Padding(sp4), s.Gap(sp5)).Children(func() {
				a.rpaRunPhonesSection(st)
				a.rpaRunDataSection(st)
				a.rpaRunVarsSection(st)
				a.rpaRunOptionsSection(st)
			})
		})

		// Footer.
		a.rpaRunPanelFooter(st, closePanel)
	})
}

func (a *app) rpaRunPhonesSection(st *rpaRunPanelState) {
	mg.Column().Style(s.Gap(sp2)).Children(func() {
		mg.Row().Style(s.Align(s.Center), s.Gap(sp2)).Children(func() {
			sectionLabel(locales.RpaRunPhones())
			mg.Spacer()
			mg.Text(func() string {
				return strconv.Itoa(st.phones.Len())
			}).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		})
		mg.Dynamic(func() {
			devs := a.devices.Get()
			if len(devs) == 0 {
				mg.Text(locales.PhoneNoPhones()).Style(caption, s.TextColor(pal.ink3), s.Padding(sp2, 0))
				return
			}
			mg.Column().Style(s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg), s.Overflow(s.Clip)).Children(func() {
				for i, d := range devs {
					dev := d
					offline := dev.Status == gateway.DeviceOffline
					needUSB := !offline && strings.EqualFold(strings.TrimSpace(st.flow.Transport), "usb_only") && !rpaIsUSB(dev)
					qJob, qWhy := a.rpaQuarantinedIn(st.flow.ID, dev.Info.ID)
					quarantined := qJob != ""
					disabled := offline || needUSB || quarantined

					if disabled && st.phones.Has(dev.Info.ID) {
						st.phones.Delete(dev.Info.ID)
					}

					rowStyle := s.Of(s.Padding(8, sp3), s.Align(s.Center), s.Gap(sp2))
					if i > 0 {
						rowStyle = s.Of(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line))
					}
					mg.Row().Style(rowStyle).Children(func() {
						checked := func() bool { return st.phones.Has(dev.Info.ID) }
						btnStyle := s.Of(s.Grow(1), s.MinWidth(0), s.Gap(sp2), s.Align(s.Center), s.Justify(s.Start))
						if disabled {
							btnStyle = s.Of(btnStyle, s.Opacity(0.55))
						}
						mg.ButtonBase().Disabled(disabled).Label(dev.Info.Name).
							Style(btnStyle).
							OnClick(func() {
								if disabled {
									return
								}
								if st.phones.Has(dev.Info.ID) {
									st.phones.Delete(dev.Info.ID)
								} else {
									st.phones.Add(dev.Info.ID)
								}
							}).Children(func() {
							mg.Box().Style(
								s.Size(16), s.Radius(4), s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.panel),
								s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
								s.When(checked, s.Background(pal.accentBtn), s.BorderColor(pal.accentBtn)),
							).Children(func() {
								mg.Show(checked, func() {
									mg.Icon(icCheck).Style(s.FontSize(11), s.TextColor(pal.white))
								})
							})
							mg.Text(cmp.Or(dev.Info.Name, dev.Info.ID)).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							switch {
							case offline:
								mg.Text(locales.JobsAway()).Style(caption, s.TextColor(pal.ink3), s.NoShrink(true))
							case needUSB:
								pill(locales.RpaPhoneNeedUSB(), pal.amber, pal.amberTint)
							case quarantined:
								pill(locales.RpaPhonePaused(), pal.amber, pal.amberTint).Tooltip(qWhy)
							default:
								tr := "Wi-Fi"
								if rpaIsUSB(dev) {
									tr = "USB"
								}
								mg.Text(tr).Style(caption, s.TextColor(pal.ink3), s.NoShrink(true))
							}
						})
						if quarantined {
							button(locales.RpaRejoinPhone(), btnOpt{small: true}).OnClick(func() {
								a.jobDo(locales.JobsCallRejoin(), func() error {
									if err := a.opt.Pilot.Rejoin(qJob, dev.Info.ID); err != nil {
										return err
									}
									a.post(func() { st.phones.Add(dev.Info.ID) })
									return nil
								})
							})
						}
					})
				}
			})
		})
	})
}

func (a *app) rpaRunDataSection(st *rpaRunPanelState) {
	stepDS := st.flow.StepDatasets()
	mg.Column().Style(s.Gap(sp2)).Children(func() {
		sectionLabel(locales.RpaRunData())

		// Show step-bound datasets when any step defines Step.Dataset.
		if len(stepDS) > 0 {
			mg.Dynamic(func() {
				dsList := a.datasets.Get().List
				findDS := func(id string) (dataset.Info, bool) {
					for _, d := range dsList {
						if d.ID == id {
							return d, true
						}
					}
					return dataset.Info{}, false
				}
				mg.Column().Style(s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg), s.Overflow(s.Clip)).Children(func() {
					rowIdx := 0
					renderSteps := func(steps []spec.Step) {
						for i, step := range steps {
							if step.Dataset == "" {
								continue
							}
							rowSt := s.Of(s.Padding(8, sp3), s.Align(s.Center), s.Gap(sp2))
							if rowIdx > 0 {
								rowSt = s.Of(rowSt, s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line))
							}
							rowIdx++
							info, ok := findDS(step.Dataset)
							mg.Row().Style(rowSt).Children(func() {
								mg.Icon(icDatasets).Style(s.FontSize(iconSmall), s.TextColor(pal.accentInk), s.NoShrink(true))
								mg.Text(fmt.Sprintf("%d. %s", i+1, step.Label())).Style(caption, s.TextColor(pal.ink2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
								if !ok || info.Rows == 0 {
									pill("✗ "+step.Dataset, pal.red, pal.redTint)
								} else {
									mg.Text(locales.SendDataRows(info.Name, info.Rows)).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink), s.NoShrink(true))
								}
							})
						}
					}
					renderSteps(st.flow.Steps)
					renderSteps(st.flow.Teardown)
				})
				if a.opt.Pilot != nil && a.opt.Pilot.Datasets() != nil {
					if tbl, err := a.opt.Pilot.Datasets().Get(stepDS[0]); err == nil && len(tbl.Columns) > 0 {
						rpaMaskedDataPreview(tbl, 2)
					}
				}
			})
			if len(st.vars) == 0 {
				return
			}
		}

		selectedLabel := func() string {
			id := st.datasetID.Get()
			if id == "" {
				return locales.RpaRunNoDataset()
			}
			for _, d := range a.datasets.Get().List {
				if d.ID == id {
					return locales.SendDataRows(d.Name, d.Rows)
				}
			}
			return locales.RpaRunNoDataset()
		}

		// Dataset selector button.
		mg.ButtonBase().Style(
			s.Width(s.Fill), s.Padding(8, sp3), s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line2),
			s.Background(pal.bg), s.Align(s.Center), s.Justify(s.Start), s.Gap(sp2), fade,
			s.Hover(s.Background(pal.bg2)),
		).Label(locales.RpaRunData()).PopoverMenuButton(func(m *mg.Menu) {
			cur := st.datasetID.Peek()
			m.Item(locales.RpaRunNoDataset()).Checked(cur == "").OnClick(func() { st.datasetID.Set("") })
			for _, info := range a.datasets.Peek().List {
				id := info.ID
				m.Item(locales.SendDataRows(info.Name, info.Rows)).Checked(cur == id).OnClick(func() {
					st.datasetID.Set(id)
				})
			}
		}).Children(func() {
			mg.Text(selectedLabel).Style(s.FontSize(fsSmall), s.TextColor(pal.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			mg.Icon(icChevD).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		})

		// A 2-row secret-masked preview when a dataset is selected.
		mg.DynamicOn(st.datasetID.Get, func(dsID string) {
			if dsID == "" {
				return
			}
			mg.Dynamic(func() {
				var info *dataset.Info
				for _, d := range a.datasets.Get().List {
					if d.ID == dsID {
						cp := d
						info = &cp
						break
					}
				}
				if info == nil {
					return
				}
				if a.opt.Pilot != nil && a.opt.Pilot.Datasets() != nil {
					if tbl, err := a.opt.Pilot.Datasets().Get(dsID); err == nil && len(tbl.Columns) > 0 {
						rpaMaskedDataPreview(tbl, 2)
					}
				}
			})
		})
	})
}

func rpaMaskedDataPreview(t dataset.Table, maxRows int) {
	shown := min(maxRows, len(t.Cells))
	if shown == 0 {
		return
	}
	cols := min(len(t.Columns), 4)
	mg.Column().Style(s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line), s.Overflow(s.Clip)).Children(func() {
		// Header row.
		mg.Row().Style(s.Padding(5, sp2), s.Gap(sp2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), s.Background(pal.bg2)).Children(func() {
			for c := range cols {
				mg.Text(t.Columns[c].Name).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true))
			}
		})
		for r := range shown {
			rowStyle := s.Of(s.Padding(5, sp2), s.Gap(sp2))
			if r > 0 {
				rowStyle = s.Of(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line))
			}
			mg.Row().Style(rowStyle).Children(func() {
				for c := range cols {
					val := ""
					if c < len(t.Cells[r]) {
						val = t.Cells[r][c]
					}
					colName := t.Columns[c].Name
					if val != "" && rpaIsSecretColumn(colName) {
						val = "••••••"
					}
					mg.Text(cmp.Or(val, "—")).Style(caption, s.TextColor(pal.ink), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true))
				}
			})
		}
		if len(t.Cells) > shown {
			mg.Text(locales.JobsMoreRows(len(t.Cells)-shown)).Style(caption, s.TextColor(pal.ink3), s.Padding(4, sp2))
		}
	})
}

func (a *app) rpaRunOptionsSection(st *rpaRunPanelState) {
	mg.Column().Style(s.Gap(sp3)).Children(func() {
		sectionLabel(locales.RpaRunOptions())

		// Trial toggle.
		mg.Row().Style(s.Align(s.Center), s.Gap(sp3), s.Padding(8, sp3), s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg)).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(locales.RpaRunTrialToggle()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink))
				mg.Text(locales.RpaRunTrialSub()).Style(caption, s.TextColor(pal.ink3))
			})
			toggle(st.trial, locales.RpaRunTrialToggle())
		})

		// Concurrency & retry row.
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				mg.Text(locales.JobsAtOnce()).Style(caption, s.TextColor(pal.ink3))
				mg.TextInput(st.concurrency).Placeholder(locales.SendAllPhones()).Label(locales.JobsAtOnce())
			})
			mg.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				mg.Text(locales.JobsRetry()).Style(caption, s.TextColor(pal.ink3))
				segmented(st.retry, locales.SettingsSkillsOff(), "1", "2", "3").Label(locales.JobsRetry())
			})
		})

		// Permission mode & per-row cost limit.
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				mg.Text(locales.ComposerMode()).Style(caption, s.TextColor(pal.ink3))
				shownMode := func() policy.Mode {
					if m := st.mode.Get(); m != "" {
						return m
					}
					m, _ := a.followedMode("")
					return m
				}
				mg.ButtonBase().Style(buttonStyles[btnDefault][1][0], s.Width(s.Fill), s.Justify(s.Start)).Label(locales.ComposerMode()).PopoverMenuButton(func(m *mg.Menu) {
					cur := mg.Untrack(shownMode)
					for _, md := range policy.Modes {
						mode := md
						m.Item(modeLabel(mode)).Checked(mode == cur).OnClick(func() { st.mode.Set(mode) })
					}
				}).Children(func() {
					mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
						mg.Icon(func() *mg.SVG { return modeIcon(shownMode()) }).Style(s.FontSize(iconSmall))
						mg.Text(func() string { return modeLabel(shownMode()) }).Style(s.NoWrap(true))
					})
					mg.Icon(icChevD).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
				})
			})
			mg.Column().Style(s.Width(130), s.Gap(4)).Children(func() {
				mg.Text(locales.JobsLimitCost()).Style(caption, s.TextColor(pal.ink3))
				mg.TextInput(st.costLimit).Placeholder("USD").Label(locales.JobsLimitCost())
			})
		})
	})
}

func (a *app) rpaRunPanelFooter(st *rpaRunPanelState, closePanel func()) {
	canStart := func() bool {
		if st.starting.Get() || st.phones.Len() == 0 {
			return false
		}
		dsList := a.datasets.Get().List
		for _, id := range st.flow.StepDatasets() {
			found := false
			for _, d := range dsList {
				if d.ID == id && d.Rows > 0 {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		var cols []dataset.Column
		if dsID := st.datasetID.Get(); dsID != "" {
			for _, d := range dsList {
				if d.ID == dsID {
					cols = d.Columns
				}
			}
		}
		for _, v := range st.vars {
			if !v.ok(cols) {
				return false
			}
		}
		return true
	}

	mg.Column().Style(s.Padding(sp3, sp4), s.Gap(sp2), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line), s.NoShrink(true)).Children(func() {
		redText(st.err)
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			button(locales.SettingsCancel(), btnOpt{small: true}).Disabled(st.starting).OnClick(closePanel)
			label := func() string {
				if st.trial.Get() {
					return locales.RpaStartTrial()
				}
				return locales.RpaStartRun()
			}
			mg.ButtonBase().Style(buttonStyles[btnPrimary][1][0]).Label(label).Disabled(func() bool { return !canStart() }).OnClick(func() {
				a.startFlowFromPanel(st)
			}).Children(func() {
				mg.Icon(icPlay).Style(s.FontSize(iconBody))
				mg.Text(label).Style(s.NoWrap(true))
			})
		})
	})
}

func (a *app) startFlowFromPanel(st *rpaRunPanelState) {
	if st.starting.Peek() || a.opt.Pilot == nil {
		return
	}
	st.err.Set("")

	var phones []string
	for _, d := range a.devices.Peek() {
		if st.phones.Has(d.Info.ID) {
			phones = append(phones, d.Info.ID)
		}
	}
	if len(phones) == 0 {
		return
	}

	rpaCopy := st.flow.Clone()
	spec := operator.JobSpec{
		Title:  rpaCopy.Name,
		FlowID: rpaCopy.ID,
		Flow:   &rpaCopy,
		Target: operator.Target{Phones: phones},
		Trial:  st.trial.Peek(),
		Retry:  st.retry.Peek(),
		Mode:   st.mode.Peek(),
	}
	seenOut := map[string]bool{}
	for _, step := range rpaCopy.Steps {
		if step.Agent == nil {
			continue
		}
		for _, name := range step.Agent.Outputs {
			name = strings.TrimSpace(name)
			if name == "" || seenOut[name] {
				continue
			}
			seenOut[name] = true
			spec.Outputs = append(spec.Outputs, operator.OutputField{Name: name, Type: operator.FieldText})
		}
	}
	if len(st.vars) > 0 {
		spec.Vars = map[string]operator.FlowVar{}
		for _, v := range st.vars {
			spec.Vars[v.name] = v.source()
		}
	}
	if dsID := st.datasetID.Peek(); dsID != "" {
		spec.Dist = operator.DistRows
		spec.Source = operator.Source{Kind: operator.SourceDataset, Dataset: dsID}
	} else if len(rpaCopy.StepDatasets()) > 0 {
		spec.Dist = operator.DistRows
		spec.Source = operator.Source{Kind: operator.SourceNone}
	} else {
		spec.Dist = operator.DistEach
		spec.Source = operator.Source{Kind: operator.SourceNone}
	}
	if raw := strings.TrimSpace(st.concurrency.Peek()); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			st.err.Set(locales.JobsAtOnce())
			return
		}
		spec.Concurrency = n
	}
	if raw := strings.TrimSpace(st.costLimit.Peek()); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			st.err.Set(locales.JobsLimitCost())
			return
		}
		spec.PerRow.Cost = v
	}

	cfg := a.pilotConfig()
	st.starting.Set(true)
	a.async.Go(func() {
		id, err := a.opt.Pilot.StartJob(cfg, spec)
		a.post(func() {
			st.starting.Set(false)
			if err != nil {
				st.err.Set(a.errorText(err))
				return
			}
			a.rpa.runPanel.Set(nil)
			a.readJobs()
			a.openJob(id)
		})
	})
}

// --- Flow Run Detail (Row × Step Matrix) ---

type rpaCellSelection struct {
	row     int
	section string // "preflight", "step", "teardown", "row"
	idx     int
}

func (a *app) rpaRunDetailPage(jobID string) {
	now := clockEvery(time.Second)
	selected := mg.NewSignal(rpaCellSelection{})
	stopAsk := mg.NewSignal(false)
	del := newDeleteAsk()

	job := mg.NewMemoFunc(func() operator.Job {
		for _, j := range a.jobs.list.Get() {
			if j.ID == jobID {
				return j
			}
		}
		return operator.Job{ID: jobID}
	}, func(x, y operator.Job) bool { return reflect.DeepEqual(x, y) })

	rows := mg.NewMemoFunc(func() []jobRow { return a.jobRows(job.Get()) }, sameRows)

	// Lightweight jobView adapter so we can reuse writeBackBanner() directly without duplication.
	jv := &jobView{a: a, id: jobID, c: mg.Current(), job: job, rows: rows, now: now}

	// Header with breadcrumb: RPA › <Flow Name> › <When> 的运行.
	pageHeader(func() {
		rpaBreadcrumbLink(locales.RpaTitle(), func() {
			a.jobs.open.Set("")
			a.rpa.resetToList()
		})
		mg.Icon(icChevR).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		mg.Dynamic(func() {
			j := job.Get()
			rpaID := jobFlowID(j)
			rpaName := cmp.Or(j.Spec.Heading(), rpaID)
			if rpaID != "" {
				rpaBreadcrumbLink(rpaName, func() { a.openFlow(rpaID, rpaTabRuns) })
			} else {
				mg.Text(rpaName).Style(titleText, s.SingleLine(true))
			}
		})
		mg.Icon(icChevR).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		mg.Text(func() string {
			j := job.Get()
			when := startedLabel(j.Started, now.Get())
			if when == "" {
				return j.ID
			}
			return locales.RpaRunBreadcrumb(when)
		}).Style(titleText, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		jobStateChip(func() operator.JobState { return job.Get().State })
		mg.Spacer()
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mg.DynamicOn(func() operator.JobState { return job.Get().State }, func(st operator.JobState) {
				switch st {
				case operator.JobRunning:
					button(locales.JobsPause(), btnOpt{small: true, icon: icPause}).OnClick(func() {
						a.jobDo(locales.JobsCallPause(), func() error { return a.opt.Pilot.PauseJob(jobID) })
					})
					button(locales.TasksStop(), btnOpt{small: true, kind: btnRed, icon: icStop}).OnClick(func() { stopAsk.Set(true) })
				case operator.JobPaused, operator.JobInterrupted:
					button(locales.JobsResume(), btnOpt{small: true, kind: btnPrimary, icon: icPlay}).Disabled(a.jobs.busy).OnClick(func() {
						a.resumeJob(jobID)
					})
					if st == operator.JobPaused {
						button(locales.TasksStop(), btnOpt{small: true, kind: btnRed, icon: icStop}).OnClick(func() { stopAsk.Set(true) })
					}
				case operator.JobProposed:
					button(locales.TasksStop(), btnOpt{small: true, kind: btnRed}).OnClick(func() {
						a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(jobID); return nil })
					})
					button(locales.JobsCallStart(), btnOpt{small: true, kind: btnPrimary, icon: icPlay}).Disabled(a.jobs.busy).OnClick(func() {
						a.confirmJob(jobID)
					})
				default:
					mg.Dynamic(func() {
						again := retryable(rows.Get())
						if len(again) > 0 {
							button(locales.JobsRetryFailed(len(again)), btnOpt{small: true, kind: btnPrimary, icon: icRetry}).Disabled(a.jobs.busy).OnClick(func() {
								a.retryRows(jobID, again)
							})
						}
					})
					if flow := rpaFlowForJob(a, job.Peek()); flow != nil {
						specCopy := flow.Clone()
						button(locales.RpaRunAgain(), btnOpt{small: true, icon: icPlay}).OnClick(func() {
							a.openFlowRunPanel(specCopy, false)
						})
					}
					mg.Show(func() bool { j := job.Get(); return len(j.Rows) > 0 || len(j.Subs) > 0 }, func() {
						button(locales.JobsExport(), btnOpt{small: true, icon: icExport}).PopoverMenuButton(func(m *mg.Menu) {
							m.Item(locales.DatasetsExport()).OnClick(func() { a.exportJob(job.Peek(), "csv") })
							m.Item(locales.JobsExportJSON()).OnClick(func() { a.exportJob(job.Peek(), "json") })
						})
					})
					iconButton(icDelete, locales.SettingsDelete(), locales.SettingsDelete(), false).OnClick(func() {
						del.ask(job.Peek().Spec.Heading())
					})
				}
			})
		})
	})

	// Body + optional right evidence drawer.
	mg.Box().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		mg.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Padding(sp4, sp6, sp4, sp6), s.Gap(sp3)).Children(func() {
			// Progress bar + summary meta.
			mg.Column().Style(s.Gap(5), s.NoShrink(true)).Children(func() {
				rowBar(func() []rowKind { return rowKinds(rows.Get()) }, 8).Label(func() string { return countsLine(rows.Get()) })
				mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
					mg.Text(func() string {
						rs := rows.Get()
						return strconv.Itoa(kindCounts(rs)[rowDone]) + " / " + strconv.Itoa(len(rs))
					}).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.TextColor(pal.ink), s.NoShrink(true))
					mg.Text(func() string {
						j := job.Get()
						return jobMeta(j, len(rows.Get())) + " · " + usageJob(j, now.Get)
					}).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0))
				})
			})

			// Trial banner when awaiting continue.
			a.rpaTrialBanner(jobID, job, rows)

			// Quarantined phones strip with inline Rejoin.
			a.rpaQuarantinedBanner(jobID, job)

			// Needs-you banner when live.
			mg.Show(func() bool { return job.Get().State.Live() }, func() {
				a.jobNeedsLine(needsJob{jobID, job.Get})
			})

			// Write-back banner when ended.
			mg.Show(func() bool { st := job.Get().State; return !st.Live() && st != operator.JobProposed }, func() {
				jv.writeBackBanner()
			})

			// Row × Step Matrix.
			a.rpaRunMatrix(job, rows, now, selected)
		})

		// Clickable cell evidence inspector panel.
		a.rpaRowDrawer(jobID, job, rows, selected, now)
	})

	mg.AlertDialog(stopAsk, func() string { return locales.JobsStopTitle(job.Get().Spec.Heading()) }, "",
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.TasksStop(), Destructive: true, OnClick: func() {
			a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(jobID); return nil })
		}})
	del.dialog(func(string) {
		a.jobs.open.Set("")
		a.jobDo(locales.JobsCallDelete(), func() error { return a.opt.Pilot.DeleteJob(jobID) })
	})
}

func rpaFlowForJob(a *app, j operator.Job) *spec.Flow {
	if j.Spec.Flow != nil {
		return j.Spec.Flow
	}
	if j.Spec.FlowID != "" {
		for _, flow := range a.rpa.list.Peek() {
			if flow.ID == j.Spec.FlowID {
				cp := flow.Clone()
				return &cp
			}
		}
	}
	return nil
}

func (a *app) rpaTrialBanner(jobID string, job *mg.Memo[operator.Job], rows *mg.Memo[[]jobRow]) {
	mg.Show(func() bool {
		j := job.Get()
		return j.Spec.Trial && !j.Continued && j.State.Live()
	}, func() {
		mg.Row().Style(s.Padding(sp3, sp4), s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.accent.Alpha(0.3)), s.Background(pal.accentTint), s.Align(s.Center), s.Gap(sp3), s.NoShrink(true)).Children(func() {
			mg.Dynamic(func() {
				rs := rows.Get()
				rest := max(len(rs)-1, 0)
				passed := len(rs) > 0 && (rs[0].kind == rowDone || rs[0].kind == rowReview)
				title := locales.JobsTrial()
				if passed {
					title = locales.RpaTrialPassed()
				}
				mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.accentInk))
					if len(rs) > 0 {
						mg.Text(joinDot(rowTitle(rs[0]), rs[0].sub.DeviceName, rs[0].kind.label())).Style(caption, s.TextColor(pal.ink2), s.SingleLine(true))
					}
				})
				kind := btnDefault
				if passed {
					kind = btnPrimary
				}
				button(locales.RpaContinueRest(rest), btnOpt{small: true, kind: kind, icon: icPlay}).OnClick(func() {
					a.jobDo(locales.JobsCallContinue(), func() error { return a.opt.Pilot.ContinueJob(jobID) })
				})
			})
		})
	})
}

func (a *app) rpaQuarantinedBanner(jobID string, job *mg.Memo[operator.Job]) {
	mg.Show(func() bool { return len(job.Get().Quarantined) > 0 }, func() {
		mg.Column().Style(s.Gap(sp1), s.NoShrink(true)).Children(func() {
			mg.Dynamic(func() {
				j := job.Get()
				var devIDs []string
				for id := range j.Quarantined {
					devIDs = append(devIDs, id)
				}
				slices.Sort(devIDs)
				for _, devID := range devIDs {
					id := devID
					reason := j.Quarantined[id]
					mg.Row().Style(s.Padding(8, sp3), s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.amberEdge), s.Background(pal.amberTint), s.Align(s.Center), s.Gap(sp3)).Children(func() {
						mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amber), s.NoShrink(true))
						mg.Text(a.jobPhoneName(j, id)).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.NoShrink(true))
						mg.Text(cmp.Or(reason, locales.RpaPhonePaused())).Style(caption, s.TextColor(pal.amber), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						button(locales.RpaRejoinPhone(), btnOpt{small: true}).OnClick(func() {
							a.jobDo(locales.JobsCallRejoin(), func() error { return a.opt.Pilot.Rejoin(jobID, id) })
						})
					})
				}
			})
		})
	})
}

// rpaRunMatrix renders the Row × Step matrix for a flow run.
func (a *app) rpaRunMatrix(job *mg.Memo[operator.Job], rows *mg.Memo[[]jobRow], now *mg.Signal[time.Time], selected *mg.Signal[rpaCellSelection]) {
	mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg)).Children(func() {
		mg.Dynamic(func() {
			j := job.Get()
			rs := rows.Get()
			flow := rpaFlowForJob(a, j)
			var steps []spec.Step
			hasPre := false
			hasTear := false
			if flow != nil {
				steps = flow.Steps
				hasPre = flow.Preflight != nil && len(flow.Preflight.Checks) > 0
				hasTear = len(flow.Teardown) > 0
			} else if len(rs) > 0 && rs[0].sub.Flow != nil {
				for _, sr := range rs[0].sub.Flow.Steps {
					steps = append(steps, spec.Step{ID: sr.ID, Title: sr.Title, Kind: sr.Kind})
				}
				hasPre = len(rs[0].sub.Flow.PreflightChecks) > 0
				hasTear = len(rs[0].sub.Flow.TeardownSteps) > 0
			}
			hasOut := len(j.Spec.Outputs) > 0

			if len(rs) == 0 {
				mg.Text(locales.JobsNoRows()).Style(secondary, s.TextColor(pal.ink3), s.Padding(sp4))
				return
			}

			mg.Column().Style(s.Width(s.Fill)).Children(func() {
				// Header row.
				mg.Row().Style(s.Padding(8, sp3), s.Gap(sp2), s.Align(s.Center), s.Background(pal.bg2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
					mg.Text("#").Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Width(140), s.NoShrink(true))
					mg.Text(locales.AskPhone()).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Width(104), s.NoShrink(true))
					if hasPre {
						mg.Text(locales.RpaSectionBefore()).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Width(52), s.TextAlign(s.Center), s.NoShrink(true))
					}
					for i, st := range steps {
						tip := cmp.Or(st.Title, st.ID)
						mg.Text(strconv.Itoa(i+1)).Tooltip(tip).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Width(42), s.TextAlign(s.Center), s.NoShrink(true))
					}
					if hasTear {
						mg.Text(locales.RpaSectionAfter()).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Width(52), s.TextAlign(s.Center), s.NoShrink(true))
					}
					if hasOut {
						mg.Text(locales.RpaOutputs()).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Grow(1), s.MinWidth(90))
					} else {
						mg.Spacer()
					}
					mg.Text(locales.JobsColTime()).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Width(64), s.TextAlign(s.End), s.NoShrink(true))
				})

				// Data rows.
				for _, r := range rs {
					row := r
					mg.Row().Style(s.Padding(8, sp3), s.Gap(sp2), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), s.Hover(s.Background(pal.bg2))).Children(func() {
						// Row name cell.
						mg.ButtonBase().Style(s.Width(140), s.NoShrink(true), s.Justify(s.Start), s.Gap(6), s.Align(s.Center)).
							Label(rowTitle(row)).OnClick(func() {
							selected.Set(rpaCellSelection{row: row.n, section: "row", idx: 0})
						}).Children(func() {
							dot(kindColor(row.kind), func() bool { return row.kind.live() })
							mg.Text(rowTitle(row)).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						})

						// Phone cell.
						mg.Text(cmp.Or(row.sub.DeviceName, "—")).Style(caption, s.TextColor(pal.ink2), s.Width(104), s.NoShrink(true), s.SingleLine(true))

						res := row.sub.Flow
						// Preflight cell.
						if hasPre {
							glyph, ink, fill := rpaPreflightCellState(res)
							rpaMatrixCell(glyph, ink, fill, 52, locales.RpaSectionBefore(), func() bool {
								sel := selected.Get()
								return sel.row == row.n && sel.section == "preflight"
							}, func() {
								selected.Set(rpaCellSelection{row: row.n, section: "preflight", idx: 0})
							})
						}

						// Step cells 1..N.
						for i, st := range steps {
							idx := i
							glyph, ink, fill := rpaStepCellState(res, st.ID, idx, row.kind)
							tip := cmp.Or(st.Title, st.ID)
							rpaMatrixCell(glyph, ink, fill, 42, tip, func() bool {
								sel := selected.Get()
								return sel.row == row.n && sel.section == "step" && sel.idx == idx
							}, func() {
								selected.Set(rpaCellSelection{row: row.n, section: "step", idx: idx})
							})
						}

						// Teardown cell.
						if hasTear {
							glyph, ink, fill := rpaTeardownCellState(res)
							rpaMatrixCell(glyph, ink, fill, 52, locales.RpaSectionAfter(), func() bool {
								sel := selected.Get()
								return sel.row == row.n && sel.section == "teardown"
							}, func() {
								selected.Set(rpaCellSelection{row: row.n, section: "teardown", idx: 0})
							})
						}

						// Outputs summary cell.
						if hasOut {
							outText := rpaOutputsSummary(j.Spec.Outputs, row)
							outInk := pal.accentInk
							if outText == "—" {
								outInk = pal.ink3
							}
							mg.Text(outText).Style(caption, s.TextColor(outInk), s.Grow(1), s.MinWidth(90), s.SingleLine(true))
						} else {
							mg.Spacer()
						}

						// Elapsed time cell.
						mg.Text(func() string { return rowElapsed(row.sub, now.Get) }).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.Width(64), s.TextAlign(s.End), s.NoShrink(true))
					})
				}
			})
		})
	})
}

func rpaMatrixCell(glyph string, ink, fill s.Color, width float32, tooltip string, active func() bool, onClick func()) {
	mg.Box().Style(s.Width(width), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		mg.ButtonBase().Label(tooltip).Tooltip(tooltip).AccessSelected(active).Style(
			s.Width(30), s.Height(24), s.Radius(6), s.Background(fill), s.Align(s.Center), s.Justify(s.Center),
			s.BorderWidth(1), s.BorderColor(s.Transparent), fade,
			s.Hover(s.BorderColor(pal.line2)),
			s.When(active, s.BorderColor(pal.accent)),
		).OnClick(onClick).Children(func() {
			mg.Text(glyph).Style(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.TextColor(ink))
		})
	})
}

func rpaPreflightCellState(res *engine.Result) (glyph string, ink, fill s.Color) {
	if res == nil || len(res.PreflightChecks) == 0 {
		return "·", pal.ink3, pal.bg3
	}
	for _, c := range res.PreflightChecks {
		if !c.Passed {
			return "✗", pal.red, pal.redTint
		}
	}
	return "✓", pal.green, pal.green.Alpha(0.12)
}

func rpaStepCellState(res *engine.Result, stepID string, idx int, kind rowKind) (glyph string, ink, fill s.Color) {
	if res != nil {
		var rep *engine.StepReport
		for i := range res.Steps {
			if res.Steps[i].ID == stepID || (stepID == "" && i == idx) {
				rep = &res.Steps[i]
				break
			}
		}
		if rep != nil {
			switch rep.Status {
			case engine.StepPassed:
				if rep.Fallback {
					return "⚡", pal.amber, pal.amberTint
				}
				return "✓", pal.green, pal.green.Alpha(0.12)
			case engine.StepFailed:
				return "✗", pal.red, pal.redTint
			case engine.StepStopped:
				return "■", pal.ink3, pal.bg3
			case engine.StepSkipped:
				return "—", pal.ink3, pal.bg3
			}
		}
	}
	if kind.live() {
		return "⋯", pal.accentInk, pal.accentTint
	}
	return "·", pal.ink3, pal.bg3
}

func rpaTeardownCellState(res *engine.Result) (glyph string, ink, fill s.Color) {
	if res == nil || (!res.TeardownRan && len(res.TeardownSteps) == 0) {
		return "·", pal.ink3, pal.bg3
	}
	if res.TeardownPassed {
		return "✓", pal.green, pal.green.Alpha(0.12)
	}
	return "✗", pal.amber, pal.amberTint
}

func rpaOutputsSummary(fields []operator.OutputField, r jobRow) string {
	var parts []string
	for _, f := range fields {
		if v, ok := r.sub.Values[f.Name]; ok {
			t := valueText(v)
			if t != "" {
				parts = append(parts, f.Name+"="+t)
			}
		}
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " · ")
}
