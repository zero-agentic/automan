package ui

import (
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/schedule"
)

// TestRPAScreenshots captures every major RPA surface at 2x scale
// when AUTOMAN_SCREENSHOTS is set.
func TestRPAScreenshots(t *testing.T) {
	shot := shotWriter(t)
	lang := "zh-Hans"

	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		ta, fp, _ := newAskApp(t, true, true)
		tt := shotTester(t, ta, lang, dark, 1280, 820)
		ta.api.Play(fakeapi.ThreePhones)
		ta.sync()
		tt.Frame()

		// 1. Empty list
		press(t, tt, locales.RpaTitle())
		frameUntil(t, ta, tt, locales.RpaEmptyTitle())
		settle(tt)
		shot(tt, "01-empty-"+theme+".png")

		// 2. New flow: as it opens, typed in, and generating.
		// The fake lists the older ones last first, as the runner does.
		fp.older = []operator.Status{
			shotConv(ta, "c3", "卸载 TempHelper 并清理残留", 26*time.Hour),
			shotConv(ta, "c2", "在门店 App 里查 3 家门店的招牌套餐价格", 3*time.Hour),
			shotConv(ta, "c1", "打开设置，把 WLAN 关掉再确认已关闭", 10*time.Minute),
		}
		press(t, tt, locales.RpaNew())
		frameUntil(t, ta, tt, locales.RpaNewTitle())
		settle(tt)
		shot(tt, "02-new-default-"+theme+".png")

		tt.Type("每天早上打开门店 App，记录 3 家门店的招牌套餐价格")
		settle(tt)
		shot(tt, "02-new-typed-"+theme+".png")

		fp.mu.Lock()
		fp.genHold = true
		fp.mu.Unlock()
		press(t, tt, locales.RpaGenerate())
		settle(tt)
		shot(tt, "02-new-generating-"+theme+".png")
		press(t, tt, locales.TasksStop())
		fp.mu.Lock()
		fp.genHold = false
		fp.mu.Unlock()
		ta.rpa.newOpen.Set(false)
		settle(tt)
		fp.older = nil

		// Seed realistic flows, two distinct datasets, schedule, and runs.
		ds, err := fp.datasets.Save(dataset.Table{
			Info: dataset.Info{
				Name: "业务账号表",
				Columns: []dataset.Column{
					{Name: "account"},
					{Name: "password"},
				},
			},
			Cells: [][]string{
				{"ops-01@example.com", "Sup3rS3cret!"},
				{"ops-02@example.com", "An0therPass!"},
				{"ops-03@example.com", "Th1rdPass!"},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		dsStores, err := fp.datasets.Save(dataset.Table{
			Info: dataset.Info{
				Name: "门店清单",
				Columns: []dataset.Column{
					{Name: "store_name"},
				},
			},
			Cells: [][]string{
				{"上海静安店"},
				{"北京朝阳店"},
				{"深圳南山店"},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		wf1, err := fp.flows.Save(spec.Flow{
			Version:   1,
			Name:      "门店价格每日巡检",
			Platform:  "ios",
			Transport: "usb_only",
			Guards: spec.Guard{
				DenyBlindTap: true,
				DenyLabels:   []string{"升级安全设置", "开启双重认证"},
				AskLabels:    []string{"确认付款"},
			},
			Preflight: &spec.Preflight{
				OnDirty: spec.PreflightRunTeardown,
				Checks: []spec.Check{
					{Kind: spec.CheckTransportUSB},
					{Kind: spec.CheckAppNotInstalled, App: "TempHelper"},
				},
			},
			Steps: []spec.Step{
				{
					ID:        "login",
					Title:     "登录业务账号",
					Kind:      spec.KindAgent,
					Sensitive: true,
					Dataset:   ds.ID,
					MaxSteps:  10,
					Timeout:   90 * time.Second,
					Guards:    spec.Guard{Apps: []string{"StoreApp"}, DenyLabels: []string{"升级安全设置"}},
					Agent:     &spec.Agent{Goal: "使用 {{account}} 和 {{password}} 登录 StoreApp", Outputs: []string{"login_ok"}},
					Verify:    []spec.Check{{Kind: spec.CheckAppForeground, App: "StoreApp"}, {Kind: spec.CheckTextShown, Text: "工作台"}},
				},
				{
					ID:       "check-price",
					Title:    "查询门店价格",
					Kind:     spec.KindAgent,
					Dataset:  dsStores.ID,
					MaxSteps: 8,
					Timeout:  60 * time.Second,
					Agent:    &spec.Agent{Goal: "打开 {{store_name}} 页面并记录当前售价", Outputs: []string{"price"}},
					Verify:   []spec.Check{{Kind: spec.CheckTextShown, Text: "门店详情"}},
				},
			},
			Teardown: []spec.Step{
				{
					ID:        "logout",
					Title:     "退出登录并清理",
					Kind:      spec.KindAgent,
					OnFailure: spec.OnFailureContinue,
					Agent:     &spec.Agent{Goal: "退出当前账号并回到主屏幕"},
					Verify:    []spec.Check{{Kind: spec.CheckTextShown, Text: "登录"}},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		wf2, err := fp.flows.Save(spec.Flow{
			Version: 1,
			Name:    "每日截屏归档",
			Steps: []spec.Step{
				{
					ID:    "open-app",
					Title: "打开应用首页",
					Kind:  spec.KindBatch,
					Batch: []spec.Op{{Tool: "launch", App: "Dinely"}},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		// Attach a schedule to wf1 if Schedules store exists.
		if ta.opt.Schedules != nil {
			_, _ = ta.opt.Schedules.Save(schedule.Schedule{
				Flow:   wf1.ID,
				Repeat: schedule.Daily,
				Times:  []string{"09:30"},
				Mode:   policy.ModeRules,
			}, time.Now())
		}

		devs := ta.devices.Peek()
		devID := devs[0].Info.ID
		now := time.Now()
		wf1Copy := wf1.Clone()
		jobRun := operator.Job{
			ID: "flowjob-shot",
			Spec: operator.JobSpec{
				Title:   wf1.Name,
				FlowID:  wf1.ID,
				Flow:    &wf1Copy,
				Dist:    operator.DistRows,
				Source:  operator.Source{Kind: operator.SourceDataset, Dataset: ds.ID},
				Outputs: []operator.OutputField{{Name: "login_ok", Type: operator.FieldText}, {Name: "price", Type: operator.FieldText}},
				Target:  operator.Target{Phones: []string{devID}},
				Trial:   true,
			},
			State:       operator.JobRunning,
			Created:     now.Add(-8 * time.Minute),
			Started:     now.Add(-8 * time.Minute),
			Quarantined: map[string]string{devID: "收尾步骤 logout 未通过验证"},
			Columns:     []string{"account", "password", "store_name"},
			Rows: [][]string{
				{"ops-01@example.com", "Sup3rS3cret!", "上海静安店"},
				{"ops-02@example.com", "An0therPass!", "北京朝阳店"},
				{"ops-03@example.com", "Th1rdPass!", "深圳南山店"},
			},
			Subs: []operator.SubTask{
				{
					Row: 1, Attempt: 1, Name: "上海静安店", Device: devID, DeviceName: "Pixel 9",
					State: operator.SubDone, Started: now.Add(-8 * time.Minute), Ended: now.Add(-6 * time.Minute), Cost: 0.04,
					Values: map[string]operator.Value{"login_ok": {Text: "yes"}, "price": {Text: "¥128"}},
					Flow: &engine.Result{
						FlowID: wf1.ID, FlowName: wf1.Name, Outcome: engine.OutcomeDone,
						PreflightChecks: []engine.CheckResult{{Check: spec.Check{Kind: spec.CheckTransportUSB}, Passed: true, Detail: "USB connected"}},
						TeardownRan:     true, TeardownPassed: true,
						Steps: []engine.StepReport{
							{ID: "login", Title: "登录业务账号", Kind: spec.KindAgent, Status: engine.StepPassed, Attempts: 1, Duration: 28 * time.Second},
							{ID: "check-price", Title: "查询门店价格", Kind: spec.KindAgent, Status: engine.StepPassed, Attempts: 1, Duration: 19 * time.Second},
						},
						TeardownSteps: []engine.StepReport{
							{ID: "logout", Title: "退出登录并清理", Kind: spec.KindAgent, Status: engine.StepPassed, Attempts: 1, Duration: 12 * time.Second},
						},
					},
				},
				{
					Row: 2, Attempt: 1, Name: "北京朝阳店", Device: devID, DeviceName: "Pixel 9",
					State: operator.SubFailed, Started: now.Add(-5 * time.Minute), Ended: now.Add(-3 * time.Minute), Cost: 0.03,
					Flow: &engine.Result{
						FlowID: wf1.ID, FlowName: wf1.Name, Outcome: engine.OutcomeQuarantined,
						PreflightChecks:  []engine.CheckResult{{Check: spec.Check{Kind: spec.CheckTransportUSB}, Passed: true, Detail: "USB connected"}},
						TeardownRan:      true,
						TeardownPassed:   false,
						QuarantineReason: "收尾步骤 logout 未通过验证",
						Steps: []engine.StepReport{
							{ID: "login", Title: "登录业务账号", Kind: spec.KindAgent, Status: engine.StepPassed, Attempts: 1, Duration: 25 * time.Second},
							{
								ID: "check-price", Title: "查询门店价格", Kind: spec.KindAgent, Status: engine.StepFailed, Attempts: 1, Duration: 41 * time.Second,
								Detail: "未在限定步数内找到门店详情页",
								Checks: []engine.CheckResult{{Check: spec.Check{Kind: spec.CheckTextShown, Text: "门店详情"}, Passed: false, Detail: "screen did not show 门店详情"}},
							},
						},
						TeardownSteps: []engine.StepReport{
							{ID: "logout", Title: "退出登录并清理", Kind: spec.KindAgent, Status: engine.StepFailed, Detail: "退出确认弹窗未关闭"},
						},
					},
				},
				{Row: 3, Attempt: 1, Name: "深圳南山店", State: operator.SubQueued},
			},
		}
		_ = wf2
		fp.jobList = []operator.Job{jobRun}
		ta.readFlows()
		ta.readDatasets()
		refreshJobs(ta, tt)

		// 3. List with live strip expanded
		ta.rpa.resetToList()
		ta.rpa.liveOpen.Set(true)
		settle(tt)
		shot(tt, "04-list-live-"+theme+".png")

		// The list with a flow picked and a row's menu open.
		ta.rpa.liveOpen.Set(false)
		press(t, tt, locales.RpaPick(wf1.Name))
		press(t, tt, locales.RpaMore())
		settle(tt)
		shot(tt, "05-list-menu-"+theme+".png")
		tt.Key(0, mg.KeyEscape)
		press(t, tt, locales.SettingsCancel())
		settle(tt)

		// 5. Flow detail (Runs tab)
		ta.openFlow(wf1.ID, rpaTabRuns)
		settle(tt)
		shot(tt, "06-detail-runs-"+theme+".png")

		// 6. Slide-over Run Panel
		ta.openFlowRunPanel(wf1, true)
		settle(tt)
		shot(tt, "07-run-panel-"+theme+".png")
		ta.rpa.runPanel.Set(nil)

		// 7. Run Detail Matrix + Evidence Drawer open
		ta.showJob(jobRun.ID)
		refreshJobs(ta, tt)
		settle(tt)
		shot(tt, "08-run-matrix-"+theme+".png")

		// Click failed step cell to open Evidence Drawer
		press(t, tt, "查询门店价格")
		settle(tt)
		shot(tt, "09-run-evidence-"+theme+".png")

		// The failed row's timeline.
		tt.Key(0, mg.KeyEscape)
		settle(tt)
		press(t, tt, "#2 北京朝阳店")
		settle(tt)
		shot(tt, "10-run-row-failed-"+theme+".png")
	}
}

// TestRPAEditorScreenshots captures the flow editor in light and dark:
// as it opens, an op, an AI step, problems, the trigger and the rules.
func TestRPAEditorScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		ta, fp, _ := newAskApp(t, true, true)
		tt := shotTester(t, ta, "zh-Hans", dark, 1440, 900)
		id := shotFlow(t, ta, fp)
		ta.openFlow(id, rpaTabSteps)
		settle(tt)
		shot(tt, "rpa-editor-1-default-"+theme+".png")

		steps := spec.At(spec.SectionSteps)
		ta.rpa.sel.Set(steps.AtStep(0).AtOp(2))
		settle(tt)
		shot(tt, "rpa-editor-2-op-"+theme+".png")

		ta.rpa.sel.Set(steps.AtStep(1))
		settle(tt)
		shot(tt, "rpa-editor-3-ai-step-"+theme+".png")

		ta.rpa.sel.Set(steps.AtStep(3).AtOp(0))
		tt.Frame()
		press(t, tt, locales.RpaCmdTap())
		ta.rpa.sel.Set(steps.AtStep(4))
		tt.Frame()
		press(t, tt, locales.RpaCmdAgent())
		tt.Frame()
		press(t, tt, locales.RpaLintOpMissingField())
		settle(tt)
		shot(tt, "rpa-editor-4-problems-"+theme+".png")

		ta.rpa.sel.Set(spec.At(spec.SectionFlow))
		settle(tt)
		shot(tt, "rpa-editor-5-trigger-"+theme+".png")

		press(t, tt, locales.RpaRulesTitle())
		settle(tt)
		shot(tt, "rpa-editor-6-rules-"+theme+".png")

		// Dragging: a command from the library onto a step's upper half,
		// which makes a new group, then a line into another group.
		ta.rpa.sel.Set(steps.AtStep(0).AtOp(2))
		settle(tt)
		shotDrag(t, tt, locales.RpaCmdKey(), "查询门店价格", -6, func() { shot(tt, "rpa-editor-7-drag-new-group-"+theme+".png") })
		shotDrag(t, tt, "稍后", "今日营业额", 6, func() { shot(tt, "rpa-editor-8-drag-move-"+theme+".png") })

		focusRow(t, tt, "稍后")
		tt.Key(mg.Shift, mg.KeyEnter)
		settle(tt)
		shot(tt, "rpa-editor-9-palette-"+theme+".png")
		tt.Key(0, mg.KeyEscape)

		tt.SetSystemMenus(false)
		if err := tt.RightClick("稍后"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		shot(tt, "rpa-editor-10-menu-"+theme+".png")
		tt.Key(0, mg.KeyEscape)
	}
}

// shotConv is an ended conversation on the first phone, ended ago.
func shotConv(ta *testApp, id, task string, ago time.Duration) operator.Status {
	end := time.Now().Add(-ago)
	return operator.Status{ID: id, Device: ta.devices.Peek()[0].Info.ID, Task: task, Started: end.Add(-2 * time.Minute), Ended: end}
}

// shotDrag drags from the middle of a to dy below the middle of b, runs
// shoot there, and gives the drag up.
func shotDrag(t *testing.T, tt *mg.Tester, a, b string, dy float32, shoot func()) {
	t.Helper()
	from, ok := tt.Find(a)
	to, ok2 := tt.Find(b)
	if !ok || !ok2 {
		t.Fatalf("no %q or %q in %q", a, b, tt.Texts())
	}
	p := mg.Point{X: to.X + 40, Y: to.Center().Y + dy}
	tt.Press(from.Center(), 0)
	tt.MoveTo(mg.Point{X: from.Center().X + 10, Y: from.Center().Y + 10})
	tt.MoveTo(p)
	tt.Frame()
	shoot()
	tt.Key(0, mg.KeyEscape)
	tt.Release(p)
	settle(tt)
}

// shotFlow saves the editor demo's flow, with its two datasets, and
// returns its id.
func shotFlow(t *testing.T, ta *testApp, fp *fakePilot) string {
	t.Helper()
	acct, err := fp.datasets.Save(dataset.Table{
		Info:  dataset.Info{Name: "业务账号表", Columns: []dataset.Column{{Name: "account"}, {Name: "password"}}},
		Cells: [][]string{{"ops-01@example.com", "pw1"}, {"ops-02@example.com", "pw2"}, {"ops-03@example.com", "pw3"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	stores, err := fp.datasets.Save(dataset.Table{
		Info:  dataset.Info{Name: "门店清单", Columns: []dataset.Column{{Name: "store_name"}}},
		Cells: [][]string{{"上海静安店"}, {"北京朝阳店"}, {"深圳南山店"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := fp.flows.Save(spec.Flow{
		Version:   spec.Version,
		Name:      "门店价格每日巡检",
		Transport: "usb_only",
		Guards:    spec.Guard{DenyBlindTap: true, DenyLabels: []string{"升级安全设置", "开启双重认证"}, AskLabels: []string{"确认付款"}},
		Popups:    []spec.Popup{{Name: "软件更新", When: spec.Check{Kind: spec.CheckTextShown, Text: "软件更新"}, Action: spec.PopupTapLabel, Target: "稍后"}},
		Preflight: &spec.Preflight{OnDirty: spec.PreflightRunTeardown, Checks: []spec.Check{
			{Kind: spec.CheckTransportUSB}, {Kind: spec.CheckAppNotInstalled, App: "TempHelper"},
		}},
		Steps: []spec.Step{
			{ID: "prepare", Title: "准备 StoreApp", Kind: spec.KindBatch, Batch: []spec.Op{
				{Tool: "app", Action: "stop", App: "StoreApp"},
				{Tool: "launch", App: "StoreApp"},
				{Tool: "tap", Find: "稍后", Role: "button", IfShown: "发现新版本"},
			}, Verify: []spec.Check{{Kind: spec.CheckAppForeground, App: "StoreApp"}}},
			{ID: "login", Title: "登录业务账号", Kind: spec.KindAgent, Dataset: acct.ID, Sensitive: true,
				Guards: spec.Guard{Apps: []string{"StoreApp"}},
				Agent:  &spec.Agent{Goal: "使用 {{account}} 和 {{password}} 登录 StoreApp", Outputs: []string{"login_ok"}},
				Verify: []spec.Check{{Kind: spec.CheckTextShown, Text: "我的门店"}}},
			{ID: "price", Title: "查询门店价格", Kind: spec.KindAgent, Dataset: stores.ID, MaxSteps: 12,
				Agent:  &spec.Agent{Goal: "搜索 {{store_name}}，进入门店详情，读出招牌套餐的价格", Outputs: []string{"price"}},
				Verify: []spec.Check{{Kind: spec.CheckVisualAssert, Prompt: "能看到招牌套餐价格", Capture: true}}},
			{ID: "report", Title: "打开报表页", Kind: spec.KindBatch, Batch: []spec.Op{
				{Tool: "tap", Find: "报表", Role: "tab"},
				{Tool: "wait_for", Any: []string{"今日营业额"}},
				{Tool: "swipe", Direction: "up", Until: "本周汇总", MaxSwipes: spec.DefaultMaxSwipes},
			}, Verify: []spec.Check{{Kind: spec.CheckTextShown, Text: "本周汇总"}}},
			{ID: "code", Title: "输入短信验证码", Kind: spec.KindHandoff, Handoff: &spec.Handoff{Message: "收到验证码后填进去，再点继续"}},
		},
		Teardown: []spec.Step{
			{ID: "logout", Title: "退出登录", Kind: spec.KindBatch, OnFailure: spec.OnFailureContinue, Batch: []spec.Op{
				{Tool: "tap", Find: "我的", Role: "tab"},
				{Tool: "swipe", Direction: "up", Until: "退出登录", MaxSwipes: spec.DefaultMaxSwipes},
				{Tool: "tap", Find: "退出登录"},
				{Tool: "tap", Find: "确认", Role: "button"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ta.readFlows()
	ta.readDatasets()
	return f.ID
}
