package operator

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

// A grant answers what the person authorized and nothing near it, on the
// phones of the job and until it ends. Each case is one question the gateway
// asks.
func TestGrantCovers(t *testing.T) {
	app := screen.App{ID: demo.DemoApp, Name: "Demo App"}
	other := screen.App{ID: demo.Chatter, Name: "Chatter"}
	install := InstallSpec{App: app, Signer: "S1", Hash: "H1"}
	base := func() Grant {
		return Grant{Job: "j1", Devices: []string{"p1"}, Apps: []string{demo.DemoApp}, Columns: []string{"Password"}, Install: &install, Clear: true,
			Expires: time.Now().Add(time.Hour)}
	}
	tests := []struct {
		name   string
		grant  func(*Grant)
		device string
		job    string
		ask    gateway.Ask
		want   bool
	}{
		{"typing a secret column in the job's app", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpType, App: app}, true},
		{"typing in another app", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpType, App: other}, false},
		{"another operation on a password field", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpTap, App: app}, false},
		{"a job with no secret column", func(g *Grant) { g.Columns = nil }, "p1", "j1", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpType, App: app}, false},
		{"a phone that is not the job's", nil, "p9", "j1", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpType, App: app}, false},
		{"another job", nil, "p1", "j2", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpType, App: app}, false},
		{"a grant that ended", func(g *Grant) { g.Expires = time.Now().Add(-time.Second) }, "p1", "j1", gateway.Ask{Rule: policy.RuleCredentials, Op: policy.OpType, App: app}, false},
		{"a rule it was not asked about", nil, "p1", "j1", gateway.Ask{Rule: policy.RulePasswords, Op: policy.OpType, App: app}, false},

		{"the file the person picked", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleInstall, Op: policy.OpInstall, App: app, Signer: "S1", FileHash: "H1"}, true},
		{"another file of the app", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleInstall, Op: policy.OpInstall, App: app, Signer: "S1", FileHash: "H2"}, false},
		{"several files, with no hash", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleInstall, Op: policy.OpInstall, App: app, Signer: "S1"}, false},
		{"the same file under another signer", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleInstall, Op: policy.OpInstall, App: app, Signer: "S2", FileHash: "H1"}, false},
		{"an install of another app", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleInstall, Op: policy.OpInstall, App: other, Signer: "S1", FileHash: "H1"}, false},
		{"no file to install", func(g *Grant) { g.Install = nil }, "p1", "j1", gateway.Ask{Rule: policy.RuleInstall, Op: policy.OpInstall, App: app, Signer: "S1", FileHash: "H1"}, false},

		{"clearing the installed app", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleClear, Op: policy.OpClear, App: app}, true},
		{"clearing by installing the file again", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleClear, Op: policy.OpClear, App: app, Signer: "S1", FileHash: "H1"}, true},
		{"clearing by installing another file", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleClear, Op: policy.OpClear, App: app, Signer: "S1", FileHash: "H2"}, false},
		{"clearing another app", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleClear, Op: policy.OpClear, App: other}, false},
		{"clearing when the person did not allow it", func(g *Grant) { g.Clear = false }, "p1", "j1", gateway.Ask{Rule: policy.RuleClear, Op: policy.OpClear, App: app}, false},
		{"an uninstall", nil, "p1", "j1", gateway.Ask{Rule: policy.RuleUninstall, Op: policy.OpUninstall, App: app}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := New(Options{})
			defer r.Close()
			g := base()
			if tc.grant != nil {
				tc.grant(&g)
			}
			jr := newJobRun(r, Job{ID: "j1"})
			jr.grant = &grantRun{Grant: g}
			r.jobs["j1"] = jr
			if got := (jobGrants{r}).Covers(tc.job, tc.device, tc.ask); got != tc.want {
				t.Errorf("covers %v, want %v", got, tc.want)
			}
		})
	}
}

// The grant's secrets: the cell of a row in a column, in an app and on a phone
// the grant covers, and every value as a mask, longest first; nothing once the
// grant ended, and what was handed out is zeroed with it.
func TestGrantSecretsEndWithTheGrant(t *testing.T) {
	sr := newSecretRig(t, 1, 3)
	hold := make(chan struct{})
	sr.smodel.setHold(hold)
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	app := screen.App{ID: demo.DemoApp}
	grants := jobGrants{sr.r}
	v, ok := grants.Secret(id, 2, "Password", "p1", app)
	if !ok || !openIs(v, sr.accounts.passwords[1]) {
		t.Fatalf("the cell of row 2: %v", ok)
	}
	for _, c := range []struct {
		name, column, device string
		app                  screen.App
	}{
		{"a column that is not secret", "Email", "p1", app},
		{"another app", "Password", "p1", screen.App{ID: demo.Chatter}},
		{"another phone", "Password", "p9", app},
	} {
		if _, ok := grants.Secret(id, 1, c.column, c.device, c.app); ok {
			t.Errorf("%s: a value", c.name)
		}
	}
	masks := grants.Masks(id)
	if len(masks) != 6 {
		t.Fatalf("%d masks", len(masks))
	}
	for i := 1; i < len(masks); i++ {
		if masks[i-1].Value.Len() < masks[i].Value.Len() {
			t.Errorf("masks are not longest first at %d", i)
		}
	}
	close(hold)
	if j := sr.settled(id); j.State != JobDone {
		t.Fatalf("%s", j.State)
	}
	eventually(t, "the grant ends", func() bool { return len(sr.r.Grants()) == 0 })
	if _, ok := grants.Secret(id, 2, "Password", "p1", app); ok || len(grants.Masks(id)) != 0 {
		t.Error("the ended grant still answers")
	}
	eventually(t, "the value handed out is zeroed", func() bool { return zeroed(v) })
}

// zeroed reports whether the value's bytes are all zero.
func zeroed(v secret.Value) bool {
	z := true
	v.Open(func(plain string) error { z = strings.Trim(plain, "\x00") == ""; return nil })
	return z
}

// openIs reports whether the value is s.
func openIs(v secret.Value, s string) bool {
	is := false
	v.Open(func(plain string) error { is = plain == s; return nil })
	return is
}

// The person confirms once, as the job starts and not a row later; denying
// starts nothing; a job that types no secret asks nothing.
func TestAuthorizeAsksOnce(t *testing.T) {
	t.Run("once for every row", func(t *testing.T) {
		sr := newSecretRig(t, 2, 6)
		id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1", "p2"))
		if err != nil {
			t.Fatal(err)
		}
		if j := sr.settled(id); j.State != JobDone {
			t.Fatalf("%s", j.State)
		}
		// Each row typed its own cells, from the grant.
		var got []string
		for _, d := range sr.devs {
			got = append(got, typed(d)...)
		}
		want := append(append(slices.Clone(sr.accounts.emails), sr.accounts.passwords...), sr.accounts.tokens...)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("typed %q", got)
		}
		sr.mu.Lock()
		defer sr.mu.Unlock()
		if len(sr.asked) != 1 || !strings.Contains(sr.asked[0], "Sign in") {
			t.Errorf("asked %q", sr.asked)
		}
	})
	t.Run("denied", func(t *testing.T) {
		sr := newSecretRig(t, 1, 2)
		sr.keys.Confirm = func(string) error { return secret.ErrCancelled }
		spec := sr.signIn("p1")
		if _, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, spec); !errors.Is(err, secret.ErrCancelled) {
			t.Errorf("error %v", err)
		}
		if len(sr.r.Jobs()) != 0 || len(sr.r.Grants()) != 0 || len(typed(sr.devs[0])) != 0 {
			t.Error("a denied job started")
		}
	})
	t.Run("no secret column used", func(t *testing.T) {
		sr := newSecretRig(t, 1, 2)
		spec := JobSpec{Dist: DistRows, Instructions: instr("Open Dinely\nSearch for {{Email}}"), Source: Source{Kind: SourceDataset, Dataset: sr.table()}, Target: Target{Phones: []string{"p1"}}}
		if plan, err := sr.r.PlanJob(spec); err != nil || plan.Needed() {
			t.Errorf("plan %+v, %v", plan, err)
		}
		id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, spec)
		if err != nil {
			t.Fatal(err)
		}
		sr.settled(id)
		sr.mu.Lock()
		defer sr.mu.Unlock()
		if len(sr.asked) != 0 {
			t.Errorf("asked %q", sr.asked)
		}
	})
}

// What a card shows and what refuses a job before it starts.
func TestPlanJob(t *testing.T) {
	sr := newSecretRig(t, 2, 4)
	in, err := ReadInstall(apk(t))
	if err != nil {
		t.Fatal(err)
	}
	if in.App.ID != demo.DemoApp || len(in.Hash) != 64 || in.Signer == "" || in.Version == "" {
		t.Errorf("the file: %+v", in)
	}
	spec := sr.installing(sr.signIn("p1", "p2"))
	spec.Apps = []string{demo.Chatter}
	plan, err := sr.r.PlanJob(spec)
	if err != nil {
		t.Fatal(err)
	}
	g := plan.Grant
	if !plan.Secrets || !plan.Needed() || plan.Rows != 4 || !slices.Equal(g.Columns, []string{"Password", "API Token"}) ||
		!slices.Equal(g.Apps, []string{demo.Chatter, demo.DemoApp}) || !slices.Equal(g.Devices, []string{"p1", "p2"}) ||
		g.Install == nil || g.Install.Hash != in.Hash || !g.Clear {
		t.Errorf("plan %+v", plan)
	}
	if len(sr.asked) != 0 {
		t.Error("planning asked the person")
	}
	for _, c := range []struct {
		name string
		edit func(*JobSpec)
		want error
	}{
		{"secrets and no app to type them in", func(s *JobSpec) { s.Install, s.ClearAfterRow = nil, false }, ErrNoGrantApps},
		{"clearing with no file", func(s *JobSpec) { s.Install = nil }, ErrClearNeedsFile},
	} {
		s := sr.installing(sr.signIn("p1"))
		c.edit(&s)
		if _, err := sr.r.PlanJob(s); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	notAPK := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(notAPK, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadInstall(notAPK); !errors.Is(err, ErrNotAPK) {
		t.Errorf("a file that is no .apk: %v", err)
	}
}

// Revoking the grant stops the rows that run, so that no row types on, and
// pauses the job; going on asks the person again and runs those rows again.
func TestRevokeGrantPausesTheJob(t *testing.T) {
	sr := newSecretRig(t, 2, 4)
	hold := make(chan struct{})
	sr.smodel.setHold(hold)
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1", "p2"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "two rows run", func() bool { j, _ := sr.r.Job(id); return running(j) == 2 })
	sr.r.RevokeGrant(id)
	var j Job
	eventually(t, "the rows stop", func() bool { j, _ = sr.r.Job(id); return running(j) == 0 })
	if j.State != JobPaused || !j.NeedsGrant || len(sr.r.Grants()) != 0 {
		t.Fatalf("%s, needs a grant %v, %d grants", j.State, j.NeedsGrant, len(sr.r.Grants()))
	}
	interrupted := 0
	for _, s := range j.Subs {
		if s.State == SubInterrupted {
			interrupted++
		}
	}
	if interrupted != 2 {
		t.Errorf("%d rows interrupted: %+v", interrupted, j.Subs)
	}
	// Nothing starts on its own while it is revoked.
	time.Sleep(10 * jobTick)
	if j, _ = sr.r.Job(id); running(j) != 0 {
		t.Fatalf("rows start without a grant: %+v", j.Subs)
	}
	sr.smodel.setHold(nil)
	close(hold)
	if err := sr.r.ResumeJob(id); err != nil {
		t.Fatal(err)
	}
	j = sr.settled(id)
	if j.State != JobDone {
		t.Fatalf("%s", j.State)
	}
	for row, s := range latest(j) {
		if s.State != SubDone {
			t.Errorf("row %d: %s", row, s.State)
		}
	}
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.asked) != 2 {
		t.Errorf("the person was asked %d times: %q", len(sr.asked), sr.asked)
	}
}

// A dataset saved or deleted under a job ends its grant: its secret cells
// are no longer the rows'. Going on is refused until the person starts the
// job again.
func TestDatasetChangeEndsTheGrant(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*secretRig, string)
		want   error
	}{
		{"saved", func(sr *secretRig, id string) {
			tb, err := sr.datasets.Get(id)
			if err != nil {
				sr.t.Fatal(err)
			}
			tb.Cells[0][0] = "other@example.test"
			if _, err := sr.datasets.Save(tb); err != nil {
				sr.t.Fatal(err)
			}
		}, ErrDatasetChanged},
		{"deleted", func(sr *secretRig, id string) {
			if err := sr.datasets.Delete(id); err != nil {
				sr.t.Fatal(err)
			}
		}, ErrNoDataset},
	} {
		t.Run(c.name, func(t *testing.T) {
			sr := newSecretRig(t, 1, 3)
			hold := make(chan struct{})
			sr.smodel.setHold(hold)
			spec := sr.signIn("p1")
			id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, spec)
			if err != nil {
				t.Fatal(err)
			}
			eventually(t, "a row runs", func() bool { j, _ := sr.r.Job(id); return running(j) == 1 })
			c.change(sr, spec.Source.Dataset)
			var j Job
			eventually(t, "the job pauses", func() bool { j, _ = sr.r.Job(id); return j.State == JobPaused && running(j) == 0 })
			if len(sr.r.Grants()) != 0 || !j.NeedsGrant {
				t.Error("the grant outlived the dataset")
			}
			if err := sr.r.ResumeJob(id); !errors.Is(err, c.want) {
				t.Errorf("resume: %v", err)
			}
		})
	}
}

// Closing Automan ends the grants and zeroes what they hold.
func TestCloseEndsGrants(t *testing.T) {
	sr := newSecretRig(t, 1, 3)
	sr.smodel.setHold(make(chan struct{}))
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	gr := sr.r.liveGrant(id)
	v, ok := (jobGrants{sr.r}).Secret(id, 1, "Password", "p1", screen.App{ID: demo.DemoApp})
	if gr == nil || !ok {
		t.Fatal("no grant")
	}
	sr.r.Close()
	if gr.live() || !zeroed(v) {
		t.Error("the grant outlived Close")
	}
}

// A row that a look at the job chose to start just before the grant ended
// does not start.
func TestRevokedJobStartsNoRow(t *testing.T) {
	sr := newSecretRig(t, 1, 3)
	sr.smodel.setHold(make(chan struct{}))
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a row runs", func() bool { j, _ := sr.r.Job(id); return running(j) == 1 })
	sr.r.RevokeGrant(id)
	eventually(t, "the row stops", func() bool { j, _ := sr.r.Job(id); return running(j) == 0 })
	if !sr.r.findJob(id).begin(assignment{Row: 3, Attempt: 1, Device: "p1"}, "Phone 1") {
		t.Fatal("begin reports the Runner closed")
	}
	if j, _ := sr.r.Job(id); running(j) != 0 || latest(j)[3].State != SubQueued {
		t.Errorf("a row started after the revoke: %+v", j.Subs)
	}
}

// stopGate holds the phones' first Stop once it is armed, which the end of
// a grant calls before it stops the rows: it closes reached, and waits until
// the test closes release.
type stopGate struct {
	Phones
	armed   atomic.Bool
	reached chan struct{}
	release chan struct{}
}

func (g *stopGate) Stop(device string) error {
	if g.armed.CompareAndSwap(true, false) {
		close(g.reached)
		<-g.release
	}
	return g.Phones.Stop(device)
}

// A job that goes on while the end of its grant is still stopping a row runs
// that row again: the row ends Interrupted, not Stopped by the person, and
// its phone stays in the job.
func TestResumeWhileARevokeStillStopsARow(t *testing.T) {
	gate := &stopGate{reached: make(chan struct{}), release: make(chan struct{})}
	sr := newSecretRig(t, 1, 2, func(o *Options) { gate.Phones, o.Phones = o.Phones, gate })
	sr.smodel.setHold(make(chan struct{}))
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a row runs", func() bool { j, _ := sr.r.Job(id); return running(j) == 1 })
	revoked := make(chan struct{})
	gate.armed.Store(true)
	go func() {
		sr.r.RevokeGrant(id)
		close(revoked)
	}()
	<-gate.reached
	if j, _ := sr.r.Job(id); j.State != JobPaused || !j.NeedsGrant {
		t.Fatalf("a revoked job is %s, needs a grant %v", j.State, j.NeedsGrant)
	}
	if err := sr.r.ResumeJob(id); err != nil {
		t.Fatal(err)
	}
	sr.smodel.setHold(nil)
	close(gate.release)
	<-revoked
	j := sr.settled(id)
	if j.State != JobDone {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	first := j.Subs[0]
	if first.State != SubInterrupted || first.Row != 1 {
		t.Errorf("the row the revoke stopped: %+v", first)
	}
	for row, s := range latest(j) {
		if s.State != SubDone || row == 1 && s.Attempt != 2 {
			t.Errorf("row %d: %s, attempt %d", row, s.State, s.Attempt)
		}
	}
}

// A job that is paused lets no phone's time away run: nothing leaves the job,
// and a phone that is still away when the job goes on has its minute anew.
func TestPausedJobKeepsNoAwayClock(t *testing.T) {
	r := New(Options{})
	defer r.Close()
	jr := newJobRun(r, Job{ID: "j1", Spec: JobSpec{Target: Target{Phones: []string{"ghost"}}}, State: JobPaused, Rows: [][]string{{}},
		Subs: []SubTask{{Row: 1, Attempt: 1, State: SubQueued}}})
	jr.step()
	if len(jr.away) != 0 {
		t.Fatalf("a paused job noted that a phone is away: %v", jr.away)
	}
	jr.job.State = JobRunning
	jr.step()
	if jr.away["ghost"].IsZero() {
		t.Error("a running job does not note that a phone is away")
	}
	jr.job.State = JobPaused
	jr.step()
	if len(jr.away) != 0 {
		t.Errorf("the clock of a phone ran on while the job was paused: %v", jr.away)
	}
}

// The job that ended lets go of its grant when it ends, and the loop ends
// that grant and no other: one that a retry made in the meantime stays.
func TestEndedJobHandsOverItsOwnGrant(t *testing.T) {
	r := New(Options{})
	defer r.Close()
	jr := newJobRun(r, Job{ID: "j1", Spec: JobSpec{Target: Target{Phones: []string{"p1"}}}, State: JobRunning, Rows: [][]string{{}},
		Subs: []SubTask{{Row: 1, Attempt: 1, State: SubDone}}})
	live := func() *grantRun { return &grantRun{Grant: Grant{Expires: time.Now().Add(time.Hour)}} }
	old := live()
	jr.grant = old
	done, ended := jr.step()
	if !done || ended != old || jr.grant != nil {
		t.Fatalf("done %v, the grant it ended with is the job's %v, held after %v", done, ended == old, jr.grant != nil)
	}
	fresh := live()
	jr.grant = fresh
	ended.end()
	if old.live() || !fresh.live() {
		t.Errorf("the old grant is live %v, the new %v", old.live(), fresh.live())
	}
}

// A job that installs or clears is for Android phones: an iPhone in it is
// refused, by name, before anything starts.
func TestJobThatInstallsRefusesAPhoneThatIsNotAndroid(t *testing.T) {
	in, err := ReadInstall(apk(t))
	if err != nil {
		t.Fatal(err)
	}
	r := New(Options{Phones: listedPhones{fakePhones{t.TempDir()}, []gateway.DeviceView{
		{Info: driver.Info{ID: "a1", Name: "Pixel", Platform: driver.Android}},
		{Info: driver.Info{ID: "i1", Name: "iPhone", Platform: driver.IOS}},
	}}})
	defer r.Close()
	spec := JobSpec{Dist: DistEach, Instructions: instr("Open it"), Install: &in, ClearAfterRow: true}
	spec.Target.Phones = []string{"a1"}
	if _, err := r.PlanJob(spec); err != nil {
		t.Errorf("an Android phone: %v", err)
	}
	spec.Target.Phones = []string{"a1", "i1"}
	for name, call := range map[string]func() error{
		"plan":  func() error { _, err := r.PlanJob(spec); return err },
		"start": func() error { _, err := r.StartJob(Config{Provider: providers.Anthropic}, spec); return err },
	} {
		var na *NotAndroidError
		if err := call(); !errors.As(err, &na) || na.Device != "i1" || na.Name != "iPhone" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(r.Jobs()) != 0 {
		t.Error("a refused job was kept")
	}
}

// listedPhones are phones with the devices a test lists.
type listedPhones struct {
	fakePhones
	views []gateway.DeviceView
}

func (p listedPhones) Devices() []gateway.DeviceView { return p.views }

// A restart leaves a job with a grant Interrupted and with no grant: Resume
// asks the person again, and the rows that were cut off run again.
func TestResumeAfterARestartAsksForTheGrantAgain(t *testing.T) {
	sr := newSecretRig(t, 2, 4)
	sr.smodel.setHold(make(chan struct{}))
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1", "p2"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "two rows run", func() bool { j, _ := sr.r.Job(id); return running(j) == 2 })
	sr.smodel.setHold(nil)
	sr.restart()
	j, _ := sr.r.Job(id)
	if j.State != JobInterrupted || !j.NeedsGrant || len(sr.r.Grants()) != 0 {
		t.Fatalf("%s, needs a grant %v, %d grants", j.State, j.NeedsGrant, len(sr.r.Grants()))
	}
	if err := sr.r.ResumeJob(id); err != nil {
		t.Fatal(err)
	}
	j = sr.settled(id)
	if j.State != JobDone || len(latest(j)) != 4 {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.asked) != 2 {
		t.Errorf("the person was asked %d times: %q", len(sr.asked), sr.asked)
	}
}

// A grant that runs out with a row at work ends it as a revoke does: the job
// pauses and the row is interrupted, before the values are zeroed.
func TestGrantExpiryInterruptsTheRows(t *testing.T) {
	sr := newSecretRig(t, 1, 3, func(o *Options) { o.GrantLife = 1500 * time.Millisecond })
	sr.smodel.setHold(make(chan struct{}))
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a row runs", func() bool { j, _ := sr.r.Job(id); return running(j) == 1 })
	var j Job
	eventually(t, "the row stops", func() bool { j, _ = sr.r.Job(id); return running(j) == 0 })
	if j.State != JobPaused || !j.NeedsGrant || len(sr.r.Grants()) != 0 {
		t.Fatalf("%s, needs a grant %v, %d grants", j.State, j.NeedsGrant, len(sr.r.Grants()))
	}
	if first := j.Subs[0]; first.State != SubInterrupted {
		t.Errorf("the row that ran: %+v", first)
	}
}
