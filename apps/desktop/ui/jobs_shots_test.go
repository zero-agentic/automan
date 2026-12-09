package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// shotJobWords are what the rows of the sample batch task say, in each
// language: its title, a done row's last words, the failure and a step.
var shotJobWords = map[string][7]string{
	"en": {"Demo App setup", "Reached the home page", "API Token is invalid", "Typing the API Token", "Plan", "Upgrade to Pro?", "Payments"},
	"zh": {"Demo App 批量配置", "已进入首页", "API Token 无效", "输入 API Token", "套餐", "升级到 Pro？", "付款"},
	"ja": {"Demo App の一括設定", "ホーム画面に到達", "API Token が無効", "API Token を入力", "プラン", "Pro にアップグレード？", "支払い"},
}

// shotJob is the sample batch task: 20 accounts over four phones, as far on as
// state says: running, or ended with a failure.
func shotJob(device, lang string, ended bool) operator.Job {
	words := shotJobWords[lang]
	now := time.Now()
	phones := []string{device, "p2", "p3", "p4"}
	names := []string{"Pixel 9", "iPhone 17", "Galaxy S25", "Xiaomi 15"}
	emails := []string{"li.na", "wang.qiang", "zhang.min", "chen.jie", "liu.yang", "yang.fan", "zhao.lei", "huang.ting", "zhou.bo", "wu.xue",
		"xu.hao", "sun.li", "ma.long", "gao.yuan", "he.tao", "lin.mei", "luo.kai", "zheng.yu", "xie.nan", "han.bing"}
	j := operator.Job{ID: "job1", Spec: operator.JobSpec{Title: words[0], Dist: operator.DistEach,
		Instructions: []operator.Instruction{{Version: 1, Text: "Sign in"}, {Version: 2, Text: "Sign in and read the plan"}},
		Outputs:      []operator.OutputField{{Name: words[4], Type: operator.FieldText}, {Name: "Pro", Type: operator.FieldBool}},
		Target:       operator.Target{Phones: phones}, Assign: operator.AssignRoundRobin, Total: 10, Concurrency: 3},
		Columns: []string{"Email"}, State: operator.JobRunning, Created: now.Add(-14 * time.Minute), Started: now.Add(-13 * time.Minute)}
	no := false
	j.Config = operator.Config{Provider: "anthropic", Model: "claude-sonnet-5-5"}.Normalize()
	for i, e := range emails {
		email := e + "@corp-test.com"
		j.Rows = append(j.Rows, []string{email})
		s := operator.SubTask{Name: email, Row: i + 1, Attempt: 1, State: operator.SubQueued, Device: phones[i%4], DeviceName: names[i%4]}
		switch {
		case i == 3:
			s.State, s.Summary = operator.SubFailed, words[2]
		case i == 4 && !ended:
			s.State, s.Summary, s.Version = operator.SubReview, words[1], 2
			s.Values = map[string]operator.Value{words[4]: {Text: "Free", Unsure: true}, "Pro": {Bool: &no}}
		case i == 9 && !ended:
			s.State, s.Held = operator.SubHeld, &operator.Held{Rule: words[6], App: "Demo App", Title: words[5], Until: now.Add(14 * time.Minute)}
		case i < 6 || ended:
			s.State, s.Summary, s.Version = operator.SubDone, words[1], 1+i%2
			s.Values = map[string]operator.Value{words[4]: {Text: []string{"Free", "Team", "Pro"}[i%3]}, "Pro": {Bool: &no}}
		case i < 9:
			s.State, s.TaskID = operator.SubRunning, fmt.Sprintf("task-%d", i)
		}
		if s.State != operator.SubQueued {
			s.Started, s.Cost, s.Steps = now.Add(-time.Duration(13-i)*time.Minute), 0.11, 9
			s.Ended = s.Started.Add(110 * time.Second)
			if s.State == operator.SubRunning {
				s.Ended = time.Time{}
			}
			if s.State == operator.SubDone && i == 0 {
				s.Files = []string{"jobs/job1/row-1/home.png"}
			}
		}
		j.Subs = append(j.Subs, s)
	}
	if ended {
		j.State, j.Ended = operator.JobFailed, now.Add(-time.Minute)
	}
	return j
}

// TestJobScreenshots writes the list of batch tasks and a batch task's page,
// at work and ended, in each language and theme.
func TestJobScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "jobs-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, fp, _ := newAskApp(t, true, true)
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			device := ta.devices[0].Info.ID
			running := shotJob(device, langShort(lang), false)
			ended := shotJob(device, langShort(lang), true)
			ended.ID, ended.Spec.Title = "job0", ended.Spec.Title+" 2"
			ended.Spec.Target.Phones = []string{"p5", "p6"}
			ended.Created, ended.Started, ended.Ended = ended.Created.Add(-26*time.Hour), ended.Started.Add(-26*time.Hour), ended.Ended.Add(-26*time.Hour)
			fp.jobList = []operator.Job{running, ended}
			fp.status[device] = operator.Status{Device: device, Job: "job1", Row: 9, Waiting: operator.WaitHandoff}
			ta.page = pageTasks
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("list"))
			ta.jobs.tab = tabHistory
			tt.Frame()
			shot(tt, name("history"))
			if _, err := fp.templates.Save(operator.Template{Name: running.Spec.Title, Spec: againSpec(running)}); err != nil {
				t.Fatal(err)
			}
			ta.jobs.tab = tabTemplates
			tt.Frame()
			shot(tt, name("templates"))
			ta.jobs.tab = tabRunning

			ta.page = pageActivity
			ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
			fp.setJob("job1", func(j *operator.Job) { j.Subs[0].TaskID = ta.act.tasks[0].ID })
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("activity"))

			ta.page = pageTasks
			ta.openJob("job1")
			refreshJobs(ta, tt)
			// The rows at work follow tasks of the gateway, which say their step.
			for k, step := range []string{"Typed “tok_9f2a71c4” into “Token”", "Tapped “Sign in”", "Waiting for you: Tapped “Verify”"} {
				id := fmt.Sprintf("task-%d", 6+k)
				ta.tasks = append(ta.tasks, gateway.TaskView{ID: id, State: gateway.TaskWorking, Steps: []gateway.StepView{{Text: step, Status: "settled", Tool: "phone_tap"}}})
			}
			tt.Frame()
			shot(tt, name("running"))

			// Needs you: a request on two phones merged, a payment asked
			// phone by phone, and a request outside tasks.
			words := shotJobWords[langShort(lang)]
			need := func(id, phone string, row int, class policy.AskClass, merge string) gateway.NeedView {
				return gateway.NeedView{ID: id, Kind: gateway.NeedApproval, DeviceID: device, DeviceName: phone, App: "Demo App", Job: "job1", Row: row,
					Title: words[5], Rule: words[6], Classes: []policy.AskClass{class}, Merge: merge, Deadline: time.Now().Add(4 * time.Minute)}
			}
			post := need("m1", "Pixel 9", 7, policy.AskPerson, "post")
			post.Title, post.Rule = words[3], "Posting"
			post2 := post
			post2.ID, post2.DeviceName, post2.Row = "m2", "Galaxy S25", 8
			ta.needs = []gateway.NeedView{post, post2, need("p1", "iPhone 17", 11, policy.AskPayment, "pay"), need("p2", "Xiaomi 15", 12, policy.AskPayment, "pay"),
				{ID: "o1", Kind: gateway.NeedApproval, DeviceID: device, DeviceName: "Pixel 9", Agent: "Claude Code", App: "Demo App", Title: words[5], Rule: words[6]}}
			code := gateway.NeedView{ID: "h1", Kind: gateway.NeedHandoff, DeviceID: device, DeviceName: "Pixel 9", Job: "job1", Row: 9, Agent: "Automan", Title: words[3]}
			code2 := code
			code2.ID, code2.DeviceID, code2.DeviceName, code2.Row = "h2", "p3", "Galaxy S25", 3
			ta.needs = append(ta.needs, code, code2)
			ta.page = pageNeeds
			tt.Frame()
			shot(tt, name("needs"))
			ta.page = pageTasks
			tt.Frame()
			shot(tt, name("needs-line"))
			ta.startQueue([]gateway.NeedView{code, code2}, words[3])
			tt.Frame()
			shot(tt, name("one-by-one"))
			ta.oneByOne = nil
			ta.page, ta.needs = pageTasks, nil
			tt.Frame()

			ta.jobs.table = true
			tt.Frame()
			shot(tt, name("table"))
			ta.jobs.row = 5
			tt.Frame()
			shot(tt, name("drawer"))
			ta.jobs.row = 0
			ta.editInstruction(running)
			tt.Frame()
			shot(tt, name("edit"))
			ta.jobs.edit.open, ta.jobs.table = false, false

			fp.setJob("job1", func(j *operator.Job) { *j = shotJob(device, langShort(lang), true) })
			delete(fp.status, device)
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("results"))

			info := saveDataset(t, fp, "Accounts", "Email\nli.na@corp-test.com\n")
			fp.setJob("job1", func(j *operator.Job) {
				j.Spec.Source = operator.Source{Kind: operator.SourceDataset, Dataset: info.ID}
			})
			ta.jobs.filter = showFailed
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("write-back"))
			ta.writeBack("job1", []string{shotJobWords[langShort(lang)][4]}, false)
			ta.waitFor(t, "the write-back", func() bool { return !ta.jobs.wb.busy })
			ta.ds.read = time.Time{}
			tt.Frame()
			tt.Frame()
			shot(tt, name("written"))
			ta.jobs.filter = showAll
		}
	}
}
