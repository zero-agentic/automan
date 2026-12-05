package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/operator"
)

// shotSteps are the steps of the sample batch task that types secrets, in each
// language: the email, the password and the token are columns of shotAccounts.
var shotSteps = map[string][]string{
	"en": {"Open the Demo App and choose Sign in", "Sign in with {{Email}} and {{Password}}", "Paste {{API Token}} into the API Token field"},
	"zh": {"打开 Demo App 并选择登录", "用 {{邮箱}} 和 {{密码}} 登录", "把 {{API Token}} 粘贴到 API Token 输入框"},
	"ja": {"Demo App を開いてログインを選ぶ", "{{メール}} と {{パスワード}} でログインする", "{{API Token}} を API Token の欄に貼り付ける"},
}

// TestGrantScreenshots writes New batch task with the authorization card, and
// Settings › Safety with the authorizations that answer now, in each language
// and theme.
func TestGrantScreenshots(t *testing.T) {
	shot := shotWriter(t)
	t.Cleanup(func(f func() bool) func() { return func() { ocrSupported = f } }(ocrSupported))
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "grants-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, fp, _ := newAskApp(t, true, true)
			tt := shotTester(t, ta, lang, dark, 1280, 1500)
			device := ta.devices[0].Info.ID
			info := saveDataset(t, fp, "Demo App accounts", shotAccounts[langShort(lang)])
			in, err := operator.ReadInstall(testAPK)
			if err != nil {
				t.Fatal(err)
			}

			ta.page = pageTasks
			tt.Frame()
			ta.openJobForm()
			tt.Frame()
			f := &ta.nj
			f.steps, f.focus, f.title = shotSteps[langShort(lang)], -1, ""
			ta.chooseJobDataset(info.ID)
			f.phones = []string{device, "p2", "p3", "p4"}
			f.robin, f.retry = true, 1
			f.install, f.clearData = &in, true
			ta.settings.PhoneCredentials = true
			tt.Frame()
			tt.Frame()
			shot(tt, name("card"))

			ta.settings.PhoneCredentials = false
			tt.Frame()
			shot(tt, name("card-off"))

			job := shotJob(device, langShort(lang), false)
			fp.jobList = []operator.Job{job}
			fp.grants = []operator.Grant{{Job: job.ID, Devices: job.Spec.Phones, Apps: []string{in.App.ID}, Columns: []string{"Password", "API Token"}, Install: &in, Clear: true,
				Expires: time.Now().Add(7 * time.Hour)}}
			ta.page, ta.set.sec = pageSettings, secSafety
			refreshJobs(ta, tt)
			tt.Frame()
			shot(tt, name("safety"))

			ocrSupported = func() bool { return false }
			tt.Frame()
			shot(tt, name("safety-no-ocr"))
			ocrSupported = func() bool { return true }
		}
	}
}
