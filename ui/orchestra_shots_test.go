package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// shotGoalWords are the sample task with a goal in each language: the goal,
// the title of a batch it proposed, four tasks with what two of them
// reported, and the orchestrator's words to the person.
var shotGoalWords = map[string]struct {
	goal, batch string
	tasks       [4]string
	reports     [2]string
	tell        string
}{
	"en": {"Run the new sign-in regression on four test phones, one sign-in method on each, and report the results in a table.", "Sign-in regression, every store account",
		[4]string{"Sign in with a phone number", "Sign in with Google", "Sign in with Apple", "Sign in with an email"},
		[2]string{"Signed in, the home page opened", "The code never arrived"},
		"Skip the email method"},
	"zh": {"在 4 部测试手机上跑新版登录回归，每部用一种登录方式，最后汇总成表格。", "登录回归，全部门店账号",
		[4]string{"用手机号登录", "用 Google 登录", "用 Apple 登录", "用邮箱登录"},
		[2]string{"已登录，进入首页", "验证码没有收到"},
		"不用测邮箱登录"},
	"ja": {"4台のテスト用スマホで新しいログインの回帰テストを行い、1台ずつ別のログイン方法で試して、結果を表にまとめる。", "ログイン回帰、全店舗のアカウント",
		[4]string{"電話番号でログイン", "Google でログイン", "Apple でログイン", "メールでログイン"},
		[2]string{"ログインしてホーム画面を開いた", "コードが届かなかった"},
		"メールでの方法は省く"},
}

// shotGoalJob is the sample task with a goal at work: two tasks ended, one
// works and one waits for a phone, and the orchestrator has told the person
// what it did so far.
func shotGoalJob(device, lang string) operator.Job {
	w := shotGoalWords[lang]
	now := time.Now()
	at := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	phones := []string{device, "p2", "p3", "p4"}
	names := []string{"Pixel 9", "iPhone 17", "Galaxy S25", "Xiaomi 15"}
	j := operator.Job{ID: "goal1", Spec: operator.JobSpec{Title: w.goal, Dist: operator.DistPlan, Instructions: []operator.Instruction{{Text: w.goal}}, Target: operator.Target{Phones: phones}, Total: 6},
		Config: operator.Config{Provider: "anthropic", Model: "claude-sonnet-5-5"}.Normalize(),
		State:  operator.JobRunning, Created: at(9), Started: at(8)}
	for i, name := range w.tasks {
		s := operator.SubTask{ID: fmt.Sprintf("s%d", i), Name: name, Row: i + 1, Attempt: 1, Device: phones[i], DeviceName: names[i],
			State: operator.SubRunning, Started: at(7), TaskID: fmt.Sprintf("task-%d", i), Steps: 9, Cost: 0.11}
		switch i {
		case 0:
			s.State, s.Summary, s.Ended = operator.SubDone, w.reports[0], at(4)
		case 1:
			s.State, s.Summary, s.Ended = operator.SubFailed, w.reports[1], at(3)
		}
		j.Subs = append(j.Subs, s)
	}
	j.Orch = &operator.Orchestrator{Steps: 12, Cost: 0.04, Log: []operator.OrchLine{
		{At: at(8), Kind: operator.OrchPhones, Count: 4},
		{At: at(8), Kind: operator.OrchSubagent, Mode: "parallel", Count: 4, IDs: []string{"s0", "s1", "s2", "s3"}},
		{At: at(6), Kind: operator.OrchWait, Count: 4, Seconds: 130},
		{At: at(2), Kind: operator.OrchMessage, Text: w.tell},
	}}
	return j
}

// TestGoalScreenshots writes the page of a task with a goal, with a batch it
// proposed, and its states, in each language and theme.
func TestGoalScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "goal-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, fp, _ := newAskApp(t, true, true)
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			device := ta.devices[0].Info.ID
			job := shotGoalJob(device, langShort(lang))
			fp.jobList = []operator.Job{job}
			ta.page = pageTasks
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("list"))

			ta.grid.sel = []string{device}
			ta.openSend()
			ta.compose.text, ta.compose.dist = shotGoalWords[langShort(lang)].goal, operator.DistPlan
			tt.Frame()
			tt.Frame()
			shot(tt, name("new"))
			ta.resetSend()
			ta.compose.page = false
			ta.page = pageTasks

			ta.openJob("goal1")
			fp.status["p3"] = operator.Status{Device: "p3", Job: "goal1", Row: 3, Waiting: operator.WaitHandoff}
			refreshJobs(ta, tt)
			// The tasks at work follow tasks of the gateway, which say their step.
			for k, step := range []string{"Typed “Sign in”", "Tapped “Continue”"} {
				id := fmt.Sprintf("task-%d", 2+k)
				ta.tasks = append(ta.tasks, gateway.TaskView{ID: id, State: gateway.TaskWorking, Steps: []gateway.StepView{{Text: step, Status: "settled", Tool: "phone_tap"}}})
			}
			tt.Frame()
			tt.Frame()
			shot(tt, name("running"))

			w := shotGoalWords[langShort(lang)]
			batch := proposeBatch(t, fp)
			fp.setJob(batch.ID, func(b *operator.Job) {
				b.Spec.Title, b.Spec.Target.Phones = w.batch, slices.Clone(job.Spec.Target.Phones)
			})
			delete(fp.status, "p3")
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("proposed"))

			fp.setJob("goal1", func(j *operator.Job) {
				j.State, j.Ended = operator.JobDone, time.Now()
				j.Subs[2].State, j.Subs[2].Summary, j.Subs[2].Ended = operator.SubDone, w.reports[0], time.Now()
				j.Subs[3].State, j.Subs[3].Summary, j.Subs[3].Ended = operator.SubStopped, "", time.Now()
				j.Orch.End, j.Orch.Summary = runtime.Done, w.reports[0]
			})
			fp.setJob(batch.ID, func(b *operator.Job) { b.State = operator.JobStopped })
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("done"))

			fp.setJob("goal1", func(j *operator.Job) { j.State, j.Orch.End, j.Orch.Summary = operator.JobInterrupted, "", "" })
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("interrupted"))

			fp.setJob("goal1", func(j *operator.Job) {
				j.Proposal = &operator.Proposal{Note: w.reports[0], Tasks: []operator.ProposedTask{
					{Phones: j.Spec.Target.Phones[:2], Instruction: j.Subs[0].Name}, {Phones: j.Spec.Target.Phones[2:], Instruction: j.Subs[2].Name}}}
				j.State, j.Subs, j.Orch.End = operator.JobProposed, nil, ""
			})
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("plan"))
			j, _ := fp.Job("goal1")
			ta.editPlan(j)
			tt.Frame()
			shot(tt, name("plan-edit"))
		}
	}
}
