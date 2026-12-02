package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/harness"
)

// shotSkill is a skill's words in each language, for the screenshots.
var shotSkill = map[string][3]string{
	"en": {"Sign in to Demo App with the test account; hand the code page to me.",
		"# Demo App sign-in\n\n1. Open Demo App and wait for the \"Sign in\" button.\n2. Tap \"Sign in\", then \"Account and password\".\n3. Automan fills in the account and password; never type the password yourself.\n4. When the \"Code\" page shows, call phone_handoff so I can type it.\n5. The \"Me\" tab means the sign-in worked.\n",
		"Reorder the latest lunch in Dinely."},
	"zh": {"登录 Demo App：打开应用，用测试账号登录，遇到验证码页面时交给我。",
		"# Demo App 登录\n\n1. 打开 Demo App，等首页出现“登录”按钮。\n2. 点“登录”，选“账号密码”。\n3. 账号和密码由 Automan 填入；不要自己输入密码。\n4. 出现“验证码”页时，调用 phone_handoff，让我来输入。\n5. 看到“我的”标签页就说明登录成功。\n",
		"用 Dinely 再点一次最近的午饭订单。"},
	"ja": {"Demo App にテストアカウントでサインインします。コード入力画面は私に渡してください。",
		"# Demo App サインイン\n\n1. Demo App を開き、「サインイン」ボタンが出るまで待ちます。\n2. 「サインイン」をタップし、「アカウントとパスワード」を選びます。\n3. アカウントとパスワードは Automan が入力します。自分でパスワードを入力しないでください。\n4. 「コード」画面が出たら phone_handoff を呼び、私に入力させてください。\n5. 「自分」タブが見えればサインイン成功です。\n",
		"Dinely で直近の昼食をもう一度注文します。"},
}

// shotPrompt is a definition's description and system prompt in each
// language, for the screenshots.
var shotPrompt = map[string][2]string{
	"en": {"Look at each step first; stop and ask when unsure.",
		"Observe first, then act.\nBefore a tap, make sure the target is the button I mean; do not tap one with a similar name.\nWhen unsure, call phone_handoff and let me decide; do not guess.\nEnd with one sentence on what you did and did not do."},
	"zh": {"每一步先观察再操作；拿不准就停下来问我。",
		"每一步先观察，再操作。\n点击之前确认目标是我要的那个按钮，名字相近的不要点。\n拿不准时调用 phone_handoff，让我来决定，不要猜。\n结束时用一句话说清楚做了什么、没做什么。"},
	"ja": {"各ステップでまず画面を確認し、迷ったら止めて私に尋ねる。",
		"まず観察してから操作します。\nタップする前に、目的のボタンであることを確認し、名前が似たボタンは押さないでください。\n迷ったときは phone_handoff を呼び、推測せず私に判断させてください。\n最後に、したことと、しなかったことを一文で伝えてください。"},
}

// TestAgentsScreenshots writes Settings › Agents' Skills and Definitions
// tabs (the lists, the import sheet, the forms), in each language and
// theme, to the folder AUTOMAN_SCREENSHOTS names.
func TestAgentsScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	shot := func(tt *mg.Tester, name string) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "agents-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, fp, tt := newAgentsApp(t, tabSkills)
			tt.SetScale(2)
			tt.SetDark(dark)
			inLanguage(t, lang, tt)
			words := shotSkill[langShort(lang)]

			// Two skills, one switched off, and a folder that is not one.
			if err := fp.skills.Write("", harness.SkillEdit{Name: "demo-app-sign-in", Description: words[0], Body: words[1],
				Android: []string{"com.demo.app"}, IOS: []string{"com.demo.app"}}); err != nil {
				t.Fatal(err)
			}
			writeSkill(t, fp, "write-like-me", words[2], "# Write like me\n")
			if err := fp.skills.SetOn("write-like-me", false); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(fp.skills.Snapshot().List()[0].Dir, "steps"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{"steps/otp.md", "steps/home.md"} {
				if err := os.WriteFile(filepath.Join(fp.skills.Snapshot().List()[0].Dir, filepath.FromSlash(f)), []byte("# "+f+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			bad := filepath.Join(filepath.Dir(fp.skills.Snapshot().List()[0].Dir), "Bad Name")
			if err := os.MkdirAll(bad, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bad, "SKILL.md"), []byte("---\nname: Bad Name\ndescription: x\n---\nx\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			ta.agents.tab = tabConnected
			tt.Frame()
			shot(tt, name("connected"))

			ta.agents.tab = tabSkills
			tt.Frame()
			tt.Frame()
			shot(tt, name("skills"))

			ta.skills.filter = filterBuiltIn
			tt.Frame()
			shot(tt, name("skills-builtin"))
			ta.skills.filter = filterAll

			ta.skills.sel = "problem:Bad Name"
			tt.Frame()
			shot(tt, name("skills-refused"))
			ta.skills.sel = ""

			src := skillFolder(t, "demo-app-sign-in", words[0], words[1], map[string]string{"steps/otp.md": "# OTP\n", "steps/home.md": "# Home\n", ".hidden": "x", "pic.bin": "\xff\xfe"})
			prev, err := fp.skills.Preview(src)
			if err != nil {
				t.Fatal(err)
			}
			ta.skills.imp = skillImport{open: true, src: src, prev: prev, gen: 1}
			tt.Frame()
			tt.Frame()
			shot(tt, name("skills-import"))
			ta.skills.imp.open = false

			ta.newSkill()
			ta.skills.form.name, ta.skills.form.desc, ta.skills.form.apps, ta.skills.form.body = "order-lunch", words[2], "com.dinely.app", words[1]
			tt.Frame()
			tt.Frame()
			shot(tt, name("skills-new"))
			ta.skills.form.open = false

			// Definitions: the built-in one, the person's, and a file refused.
			pr := shotPrompt[langShort(lang)]
			if err := fp.defs.Write("", harness.Definition{Name: "careful-operator", Description: pr[0], Kind: harness.KindOperator,
				Tools: []string{"phone_*", "-phone_app", "-phone_device", "-phone_files", "-phone_logs", "remember", "finish"},
				Model: "claude-sonnet-5-5", Steps: 30, Minutes: 10, Skills: []string{"demo-app-sign-in", "write-like-me"}, Body: pr[1]}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fp.defsDir, "risky.md"),
				[]byte("---\nname: risky\ndescription: x\ntools: [phone_connect]\n---\nx\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			ta.agents.tab, ta.defs.read = tabDefs, time.Time{}
			tt.Frame()
			tt.Frame()
			shot(tt, name("defs-builtin"))
			ta.defs.sel = "careful-operator"
			tt.Frame()
			shot(tt, name("defs"))
			ta.defs.sel = "problem:risky.md"
			tt.Frame()
			shot(tt, name("defs-refused"))
			d, _ := fp.defs.Get("careful-operator")
			ta.editDefinition(d)
			tt.Frame()
			tt.Frame()
			shot(tt, name("defs-edit"))
			ta.defs.form.open = false

			// Ask Automan's settings, with the select of the agent.
			ta.agents.tab, ta.settings.PilotAgent = tabConnected, "careful-operator"
			tall := mg.NewTester(ta.view, 1280, 1500)
			tall.SetScale(2)
			tall.SetDark(dark)
			inLanguage(t, lang, tall)
			ta.openAskSettings()
			tall.Frame()
			tall.Frame()
			shot(tall, name("ask-agent"))
		}
	}
}
