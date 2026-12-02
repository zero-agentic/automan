package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/policy"
)

// coversAll is a grant that answers every question it is asked.
func coversAll(string, string, Ask) bool { return true }

// A job's grant answers the credentials rule for a column typed into a
// password field, in place of the person, and nothing else about it: not
// text typed there, not an app that holds messages, not where another rule
// asks too.
func TestJobGrantAnswersCredentials(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name     string
		app      string
		column   string // typed as a column, else text
		preset   policy.Preset
		covers   bool
		card     bool // the person is asked
		asked    bool // the grant is asked
		wantRule string
	}{
		{name: "the grant covers it", app: "Dinely", column: "Password", covers: true, asked: true, wantRule: policy.RuleCredentials},
		{name: "the grant does not", app: "Dinely", column: "Password", card: true, asked: true, wantRule: policy.RuleCredentials},
		{name: "text, not a column", app: "Dinely", covers: true, card: true},
		{name: "a messaging app", app: "Chatter", column: "Password", covers: true, card: true},
		{name: "every action asks", app: "Dinely", column: "Password", preset: policy.PresetEvery, covers: true, card: true, asked: true, wantRule: policy.RuleCredentials},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, hd, f, _ := jobGateway(t)
			f.apps[demo.Chatter] = true
			if err := g.Policy().SetPhoneCredentials(true); err != nil {
				t.Fatal(err)
			}
			if c.covers {
				f.asks = coversAll
			}
			s := jobSession(t, g, 1)
			mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: c.app}), StatusSettled)
			pw := ref(t, s.Observe(ctx, ObserveRequest{}), "Password")
			if c.preset != 0 {
				if err := g.policy.SetPreset(c.preset); err != nil {
					t.Fatal(err)
				}
			}
			a := Action{Tool: "type", Ref: pw, Column: c.column}
			if c.column == "" {
				a.Text = "hello"
			}
			var res *Result
			if c.card {
				answer(t, g, AllowOnce, nil)
			}
			res = s.Act(ctx, Call{}, a)
			mustStatus(t, res, StatusSettled)
			if len(typedTexts(hd)) != 1 {
				t.Errorf("typed %q", typedTexts(hd))
			}
			g.Flush()
			var rules []string
			for _, ask := range f.seen {
				rules = append(rules, ask.Rule)
			}
			if got := len(f.seen) > 0; got != c.asked {
				t.Errorf("the grant was asked %v: %v", got, f.seen)
			}
			if c.asked && (f.seen[0].Rule != c.wantRule || f.seen[0].Op != policy.OpType || f.seen[0].App.ID != demo.Dinely) {
				t.Errorf("asked %+v", f.seen[0])
			}
			// The step says who answered: the job's grant, and not when the person did.
			if got := stepsSay(taskSteps(g, s), "phone_type", "Allowed by the job's authorization: “credentials” in Dinely"); got != (c.covers && !c.card) {
				t.Errorf("the step names the grant: %v", got)
			}
			for _, r := range rules {
				if r != policy.RuleCredentials {
					t.Errorf("the grant was asked about %q", r)
				}
			}
		})
	}
}

// installJobs is what the install and clear tests share: a gateway on a
// phone that has scripted packages, a job session and a grant that answers
// with covers.
func installJobs(t *testing.T, covers func(Ask) bool, opts ...func(*Options)) (*Gateway, *extraDev, *fakeJobs, *Session) {
	t.Helper()
	x := newExtraDev("pixel", "Pixel 9")
	x.pkgs = map[string]driver.Package{
		"tool":        {ID: "com.example.tool", Name: "Tool", Version: "1.0 (1)", Signer: "Dev (11111111)", SignerKey: "11111111"},
		"chat":        {ID: demo.Chatter, Name: "Chatter", Version: "9.0 (9)", Signer: "Dev (11111111)", SignerKey: "11111111"},
		"tool, again": {ID: "com.example.tool", Name: "Tool", Version: "1.0 (1)", Signer: "Dev (11111111)", SignerKey: "11111111"},
		"more":        {ID: "com.example.more", Name: "More", Version: "1.0 (1)", Signer: "Dev (11111111)", SignerKey: "11111111"},
	}
	g := newExtraGateway(t, x, opts...)
	f := newFakeJobs()
	f.asks = func(_, _ string, ask Ask) bool { return covers(ask) }
	g.SetJobs(f)
	putFile(t, g, "tool.apk", "tool")
	putFile(t, g, "chat.apk", "chat")
	putFile(t, g, "more.apk", "more")
	if err := x.Device.InstallPackage(context.Background(), []string{testAPK}); err != nil {
		t.Fatal(err)
	}
	return g, x, f, jobSession(t, g, 1)
}

// appWith runs a phone_app call that asks the person, or not.
func appWith(t *testing.T, g *Gateway, s *Session, req AppRequest, card bool) *Result {
	t.Helper()
	if !card {
		res := s.App(context.Background(), req)
		if n := len(g.Needs()); n != 0 {
			t.Errorf("%s: %d cards", req.Action, n)
		}
		return res
	}
	done := make(chan *Result, 1)
	go func() { done <- s.App(context.Background(), req) }()
	n := waitNeedKind(t, g, NeedApproval)
	if err := g.Decide(n.ID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	return <-done
}

// A job's grant answers an install of its file and a clear of its app, and
// nothing near them: not another file, not an uninstall, not a messaging
// app, not where another rule asks too, not another session's call.
func TestJobGrantAnswersInstallAndClear(t *testing.T) {
	sum := sha256.Sum256([]byte("tool"))
	toolHash := hex.EncodeToString(sum[:])
	ctx := context.Background()
	install := func(file string) AppRequest { return AppRequest{Action: "install", Paths: []string{file}} }
	for _, c := range []struct {
		name   string
		req    AppRequest
		covers func(Ask) bool
		rule   bool // a rule of the person's asks about the app too
		card   bool
		asked  bool
	}{
		{"its file", install("tool.apk"), func(a Ask) bool {
			return a.Rule == policy.RuleInstall && a.Op == policy.OpInstall && a.App.ID == "com.example.tool" && a.Signer == "11111111" && a.FileHash == toolHash
		}, false, false, true},
		{"another file", install("more.apk"), func(a Ask) bool { return a.FileHash == toolHash }, false, true, true},
		{"a messaging app", install("chat.apk"), func(Ask) bool { return true }, false, true, false},
		{"another rule asks too", install("tool.apk"), func(Ask) bool { return true }, true, true, true},
		{"its app's clear", AppRequest{Action: "clear", App: "Automan Test"}, func(a Ask) bool {
			return a.Rule == policy.RuleClear && a.Op == policy.OpClear && a.App.ID == demo.DemoApp
		}, false, false, true},
		{"another app's clear", AppRequest{Action: "clear", App: "Automan Test"}, func(a Ask) bool { return a.App.ID == "com.example.tool" }, false, true, true},
		{"an uninstall", AppRequest{Action: "uninstall", App: "Automan Test"}, func(Ask) bool { return true }, false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var opts []func(*Options)
			if c.rule {
				opts = append(opts, func(o *Options) {
					one := int(policy.PresetCommits)
					o.Policy = policy.New(policy.File{Preset: &one, Rules: []policy.Rule{
						{Name: "Ask about Tool", Match: policy.Match{App: policy.StringList{"com.example.tool"}}, Decision: policy.Ask}}}, nil)
					for cat, e := range demo.PolicyApps() {
						o.Policy.AddApps(cat, e)
					}
				})
			}
			g, x, f, s := installJobs(t, c.covers, opts...)
			res := appWith(t, g, s, c.req, c.card)
			mustStatus(t, res, StatusSettled)
			if got := len(f.seen) > 0; got != c.asked {
				t.Errorf("the grant was asked %v: %v", got, f.seen)
			}
			if got := stepsSay(taskSteps(g, s), "phone_app", "Allowed by the job's authorization: “"); got != (c.asked && !c.card) {
				t.Errorf("the step names the grant: %v", got)
			}
			switch c.req.Action {
			case "install":
				if len(x.installed) != 1 {
					t.Errorf("not installed: %v", x.installed)
				}
			case "clear":
				if got := x.Device.Inputs(); got[len(got)-1].Kind != "clear" {
					t.Errorf("inputs %+v", got)
				}
			}
		})
	}

	// The same install from a session that is not a job's asks the person,
	// and the grant is not asked.
	g, x, f, job := installJobs(t, func(Ask) bool { return true })
	job.Release(ctx, ReleaseRequest{})
	other := pilotSession(t, g, "Install")
	mustStatus(t, appWith(t, g, other, install("tool.apk"), true), StatusSettled)
	if len(f.seen) != 0 || x.installed["com.example.tool"] == "" {
		t.Errorf("asked %v, installed %v", f.seen, x.installed)
	}

	// The file changes after the grant answered, to one that reads as the
	// same package: nothing is installed.
	g, x, f, s := installJobs(t, func(Ask) bool { return true })
	f.asks = func(string, string, Ask) bool {
		putFile(t, g, "tool.apk", "tool, again")
		return true
	}
	res := s.App(ctx, install("tool.apk"))
	if !strings.Contains(res.Message, "changed after it was read") || len(x.installed) != 0 {
		t.Errorf("a file that changed after the grant answered: %+v, installed %v", res, x.installed)
	}
}

// stepsSay reports whether a step of the tool has the text in its words.
func stepsSay(steps []StepView, tool, text string) bool {
	for _, st := range steps {
		if st.Tool == tool && strings.Contains(st.Text, text) {
			return true
		}
	}
	return false
}
