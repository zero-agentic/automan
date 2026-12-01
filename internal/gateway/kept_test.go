package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/screen"
)

// pilotSession is a session of Automan's own agent.
func pilotSession(t *testing.T, g *Gateway, task string) *Session {
	t.Helper()
	s := g.OpenSession(AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true})
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(context.Background(), ConnectRequest{Task: task}), StatusSettled)
	return s
}

// keptGateway is a gateway whose virtual phone lets an agent type passwords
// and codes, on a Dinely that has a sign-in page: an email field, a
// password field, a code field that shows the code once it is typed (as
// Android's do) and a hidden passcode keypad.
func keptGateway(t *testing.T) (*Gateway, *hookDev) {
	t.Helper()
	g, hd := newHookGateway(t, func(o *Options) {
		o.Policy = loadPolicy(t, t.TempDir())
		o.DataDir = t.TempDir()
	})
	hd.setObserve(func(sc *screen.Screen) {
		if sc.App.ID != demo.Dinely {
			return
		}
		for i, l := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "FaceID", "0", "Delete"} {
			sc.Elements = append(sc.Elements, screen.Element{Role: screen.RoleButton, Label: l, Source: screen.SourceTree,
				States: []string{screen.StateNotInScreenshot}, Bounds: screen.Rect{X: 100 + i%3*250, Y: 1500 + i/3*100, W: 250, H: 100}})
		}
		code := screen.Element{Role: screen.RoleInput, Label: "Verification code", Source: screen.SourceTree,
			Bounds: screen.Rect{X: 100, Y: 1150, W: 800, H: 120}}
		if typed(hd, leakCode) {
			code.Label, code.Content = "Verification code, "+leakCode, leakCode
		}
		sc.Elements = append(sc.Elements,
			screen.Element{Role: screen.RoleInput, Label: "Email", Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1000, W: 800, H: 120}},
			code,
			screen.Element{Role: screen.RoleInput, Label: "Password", Source: screen.SourceTree,
				States: []string{screen.StatePassword}, Bounds: screen.Rect{X: 100, Y: 1300, W: 800, H: 120}})
	})
	if err := g.Policy().SetHideCodes(false); err != nil {
		t.Fatal(err)
	}
	if err := g.Policy().SetVirtualCredentials(true); err != nil {
		t.Fatal(err)
	}
	hd.SetVirtual(true)
	for deadline := time.Now().Add(3 * time.Second); !g.Devices()[0].Info.Virtual; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the phone did not become virtual")
		}
	}
	return g, hd
}

// keptText is what a result shows of its screen, whole or as a diff.
func keptText(r *Result) string {
	var b strings.Builder
	if r.Full && r.Screen != nil {
		b.WriteString(r.Screen.Render())
	}
	b.WriteString(strings.Join(r.Diff, "\n"))
	return b.String()
}

// A password and a code the agent types are in its own result, and in no
// part of Kept: not in the screen, not in the diff, and no notification.
// An ordinary field keeps its text, and the call that is not secret says so.
func TestKeptHidesTypedSecrets(t *testing.T) {
	ctx := context.Background()
	g, hd := keptGateway(t)
	s := pilotSession(t, g, "Sign in to the test account")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)

	typeInto := func(label, text string) *Result {
		obs := s.Observe(ctx, ObserveRequest{})
		return s.Act(ctx, Call{Intent: "Sign in with " + text}, Action{Tool: "type", Ref: ref(t, obs, label), Text: text})
	}
	hd.Notify("Chatter", "Your code is "+leakCode)
	res := typeInto("Verification code", leakCode)
	mustStatus(t, res, StatusSettled)
	if !res.Secret || res.Kept == nil || !res.Kept.Secret {
		t.Fatalf("a typed code is not secret: %+v", res)
	}
	// The agent's own result keeps what it reads.
	if got := keptText(res); !strings.Contains(got, leakCode) {
		t.Fatalf("the agent's result lost the code:\n%s", got)
	}
	k := res.Kept
	if got := keptText(k) + k.Message; strings.Contains(got, leakCode) || !strings.Contains(got, "Verification code, "+SecretMask) {
		t.Errorf("kept:\n%s", got)
	}
	if k.Screen == nil || k.Screen.Events != nil {
		t.Errorf("kept events: %+v", k.Screen)
	}
	for _, l := range k.Diff {
		if strings.Contains(l, "notification") {
			t.Errorf("kept holds an event: %q", l)
		}
	}
	if k.Status != res.Status || k.Device != res.Device || k.Message != res.Message {
		t.Errorf("kept differs in more than the screen: %+v vs %+v", k, res)
	}

	// The same code as it reads again: in an observation's full screen too.
	obs := s.Observe(ctx, ObserveRequest{})
	if obs.Secret || obs.Kept == nil {
		t.Fatalf("observe: secret %v, kept %v", obs.Secret, obs.Kept)
	}
	if strings.Contains(keptText(obs.Kept), leakCode) {
		t.Errorf("kept observation:\n%s", keptText(obs.Kept))
	}

	// A password, and an ordinary field.
	res = typeInto("Password", leakPassword)
	if !res.Secret || res.Kept == nil || strings.Contains(keptText(res.Kept), leakPassword) {
		t.Errorf("password: secret %v, kept %+v", res.Secret, res.Kept)
	}
	res = typeInto("Email", "sam@example.com")
	mustStatus(t, res, StatusSettled)
	if res.Secret || res.Kept == nil || res.Kept.Secret {
		t.Errorf("email is secret: %+v", res)
	}
	if keptText(res.Kept) != keptText(res) {
		t.Errorf("an ordinary result changed:\n%s\nvs\n%s", keptText(res.Kept), keptText(res))
	}
	// A refused type is secret, wherever it was refused.
	if res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: 9999, Text: leakPassword}); !res.IsError() || !res.Secret || res.Kept == nil {
		t.Errorf("a type by a gone ref: %+v", res)
	}
}

// A type that was refused before the screen was read is secret: the text may
// be a password. A call that is not a type is not.
func TestKeptSecretWithoutJudgement(t *testing.T) {
	ctx := context.Background()
	g, _ := keptGateway(t)
	other := g.OpenSession(AgentInfo{Name: "Codex"})
	defer other.Close()
	// A session that holds no lease: refused before the screen is read.
	res := other.Act(ctx, Call{}, Action{Tool: "type", Text: "hello"})
	if !res.IsError() || res.Secret || res.Kept != nil {
		t.Errorf("another agent's refused type: %+v", res)
	}
	p := g.OpenSession(AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true})
	defer p.Close()
	res = p.Act(ctx, Call{}, Action{Tool: "type", Text: "hello"})
	if !res.IsError() || !res.Secret || res.Kept == nil {
		t.Errorf("a type with no lease: %+v", res)
	}
	res = p.Act(ctx, Call{}, Action{Tool: "key", Key: "home"})
	if res.Secret {
		t.Errorf("a key is secret: %+v", res)
	}
}

// A tap on an app's hidden passcode keypad is secret, any other tap is not.
func TestKeptKeypadTap(t *testing.T) {
	ctx := context.Background()
	g, _ := keptGateway(t)
	s := pilotSession(t, g, "Unlock the app")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	obs := s.Observe(ctx, ObserveRequest{})
	res := tap(s, ref(t, obs, "8"))
	mustStatus(t, res, StatusSettled)
	if !res.Secret || res.Kept == nil || !res.Kept.Secret {
		t.Errorf("a keypad tap: %+v", res)
	}
	res = tap(s, ref(t, obs, "Email"))
	mustStatus(t, res, StatusSettled)
	if res.Secret {
		t.Errorf("a tap on a field: %+v", res)
	}
}

// A phone_batch has a Kept with each step's Kept, and says which steps are
// secret, those that did not run among them when they type.
func TestKeptBatchSteps(t *testing.T) {
	ctx := context.Background()
	g, _ := keptGateway(t)
	s := pilotSession(t, g, "Sign in to the test account")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	obs := s.Observe(ctx, ObserveRequest{})
	pw, code, email := ref(t, obs, "Password"), ref(t, obs, "Verification code"), ref(t, obs, "Email")
	res := s.Batch(ctx, BatchRequest{Call: Call{Intent: "Sign in with " + leakCode}, Steps: []Action{
		{Tool: "tap", Ref: email}, {Tool: "type", Ref: code, Text: leakCode}, {Tool: "tap", Ref: pw},
	}})
	if len(res.Steps) != 3 || res.Kept == nil || len(res.Kept.Steps) != 3 {
		t.Fatalf("batch: %+v", res)
	}
	if !slices.Equal(res.SecretSteps, []int{1}) || !res.Secret || !res.Steps[1].Secret || res.Steps[0].Secret || res.Steps[2].Secret {
		t.Errorf("secret steps %v: %v %v %v", res.SecretSteps, res.Steps[0].Secret, res.Steps[1].Secret, res.Steps[2].Secret)
	}
	if got := keptText(res.Steps[1]); !strings.Contains(got, leakCode) {
		t.Fatalf("the agent's step lost the code:\n%s", got)
	}
	for i, st := range res.Kept.Steps {
		if got := keptText(st) + st.Message; strings.Contains(got, leakCode) {
			t.Errorf("kept step %d:\n%s", i+1, got)
		}
		if st.Kept != nil {
			t.Errorf("kept step %d has a Kept", i+1)
		}
	}

	// A batch that stops before its type step: the text is in the call all
	// the same. A batch refused whole too.
	res = s.Batch(ctx, BatchRequest{Steps: []Action{
		{Tool: "tap", Ref: 9999}, {Tool: "type", Ref: pw, Text: leakPassword}, {Tool: "tap", Ref: email},
	}})
	if len(res.Steps) != 1 || !slices.Equal(res.SecretSteps, []int{1}) || !res.Secret {
		t.Errorf("a stopped batch: %d steps, secret %v %v", len(res.Steps), res.Secret, res.SecretSteps)
	}
	res = s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "key", Key: "home"}, {Tool: "type"}}})
	if !res.IsError() || res.Kept == nil {
		t.Fatalf("a bad batch: %+v", res)
	}
	res = s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "key", Key: "home"}, {Tool: "type", Text: leakPassword}, {Tool: "tap"}}})
	if !res.IsError() || !slices.Equal(res.SecretSteps, []int{1}) {
		t.Errorf("a refused batch: %+v %v", res, res.SecretSteps)
	}
}

// A blocked app the person allowed for the task has no screen in Kept, in
// the call that opens it and in those inside it; leaving it brings a whole
// screen of the other app.
func TestKeptBlockedAppHasNoScreen(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t, func(o *Options) { o.DataDir = t.TempDir() })
	s := pilotSession(t, g, "Bookkeeping")
	go func() {
		n := waitNeed(t, g)
		g.Decide(n.ID, AllowTask, "")
	}()
	res := s.Act(ctx, Call{}, Action{Tool: "launch", App: "Google Wallet"})
	mustStatus(t, res, StatusSettled)
	if dev.Current() != "wallet" || !strings.Contains(res.Screen.Render(), "4242") {
		t.Fatalf("the agent does not see the wallet: %s", res.Screen.Render())
	}
	if res.Kept == nil || res.Kept.Screen != nil || res.Kept.Full || len(res.Kept.Diff) != 0 {
		t.Errorf("kept the blocked app: %+v", res.Kept)
	}
	obs := s.Observe(ctx, ObserveRequest{})
	if obs.Kept == nil || obs.Kept.Screen != nil || len(obs.Kept.Diff) != 0 || obs.Kept.Full {
		t.Errorf("kept an observation of the blocked app: %+v", obs.Kept)
	}
	res = s.Act(ctx, Call{}, Action{Tool: "key", Key: "home"})
	mustStatus(t, res, StatusSettled)
	if res.Kept == nil || res.Kept.Screen == nil || !res.Kept.Full || strings.Contains(res.Kept.Screen.Render(), "4242") {
		t.Errorf("leaving the blocked app: %+v", res.Kept)
	}
}

// Only Automan's own agent gets Secret and Kept.
func TestKeptOnlyForTheOwnAgent(t *testing.T) {
	ctx := context.Background()
	g, _ := keptGateway(t)
	s, _ := connect(t, g, "Sign in to the test account")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	obs := s.Observe(ctx, ObserveRequest{})
	for _, res := range []*Result{
		obs,
		s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, obs, "Verification code"), Text: leakCode}),
		s.Act(ctx, Call{}, Action{Tool: "type", Ref: 9999, Text: leakCode}),
		s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "type", Text: leakCode}}}),
		s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "type", Text: leakCode}, {Tool: "type"}}}),
	} {
		if res.Kept != nil || res.Secret || res.SecretSteps != nil {
			t.Errorf("an outside agent's result has them: %+v", res)
		}
		for _, st := range res.Steps {
			if st.Kept != nil || st.Secret {
				t.Errorf("an outside agent's step has them: %+v", st)
			}
		}
	}
}

// HasTask: a task that runs, one that ended (in memory and in history),
// and one that was deleted or pruned.
func TestHasTask(t *testing.T) {
	ctx := context.Background()
	has := func(g *Gateway, id string, want bool) {
		t.Helper()
		got, err := g.HasTask(ctx, id)
		if err != nil || got != want {
			t.Errorf("HasTask(%q) = %v, %v; want %v", id, got, err, want)
		}
	}
	g, _ := newTestGateway(t, func(o *Options) { o.DataDir = t.TempDir() })
	has(g, "", false)
	has(g, "t_none", false)
	s, res := connect(t, g, "First")
	id := res.Task
	has(g, id, true)
	s.Release(ctx, ReleaseRequest{})
	has(g, id, true) // ended, in memory and history
	g.mu.Lock()
	g.ended = nil
	g.mu.Unlock()
	has(g, id, true) // in history only
	if err := g.DeleteTasks(ctx, []string{id}); err != nil {
		t.Fatal(err)
	}
	has(g, id, false)

	// Without history: what runs and what ended recently.
	n, _ := newTestGateway(t)
	s, res = connect(t, n, "Second")
	has(n, res.Task, true)
	s.Release(ctx, ReleaseRequest{})
	has(n, res.Task, true)
	n.mu.Lock()
	n.ended = nil
	n.mu.Unlock()
	has(n, res.Task, false)

	// A task that ended before the person deleted all.
	s, res = connect(t, g, "Third")
	s.Release(ctx, ReleaseRequest{})
	has(g, res.Task, true)
	if err := g.WipeHistory(ctx); err != nil {
		t.Fatal(err)
	}
	has(g, res.Task, false)
}

// phone_read_list's lines are of the screens it passes, which the history
// keeps none of; the transcript keeps them without the text typed into a
// field, while the agent's own result reads it.
func TestKeptHidesTypedSecretsInAListRead(t *testing.T) {
	ctx := context.Background()
	g, hd := keptGateway(t)
	s := pilotSession(t, g, "Sign in to the test account")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	obs := s.Observe(ctx, ObserveRequest{})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, obs, "Verification code"), Text: leakCode}), StatusSettled)
	// A line OCR read from the field's pixels, and a line of the page that
	// repeats the code.
	hd.setObserve(func(sc *screen.Screen) {
		sc.Elements = append(sc.Elements,
			screen.Element{Role: screen.RoleInput, Label: "Verification code, " + leakCode, Content: leakCode, Source: screen.SourceTree,
				Bounds: screen.Rect{X: 100, Y: 1150, W: 800, H: 120}},
			screen.Element{Role: screen.RoleText, Label: leakCode, Source: screen.SourceOCR, Bounds: screen.Rect{X: 120, Y: 1180, W: 300, H: 50}},
			screen.Element{Role: screen.RoleText, Label: "Sent " + leakCode + " by SMS", Source: screen.SourceTree,
				Bounds: screen.Rect{X: 100, Y: 1400, W: 800, H: 60}})
	})
	res := s.ReadList(ctx, ReadListRequest{Area: &screen.Rect{X: 0, Y: 900, W: 1080, H: 900}, MaxScreens: 1})
	if res.IsError() || res.Scan == nil || res.Kept == nil || res.Kept.Scan == nil {
		t.Fatalf("read list: %+v", res)
	}
	if got := scanText(res.Scan); !strings.Contains(got, leakCode) {
		t.Fatalf("the agent's own read lost the code:\n%s", got)
	}
	got := scanText(res.Kept.Scan)
	if strings.Contains(got, leakCode) || !strings.Contains(got, SecretMask) || !strings.Contains(got, "Sent "+SecretMask+" by SMS") {
		t.Errorf("kept read:\n%s", got)
	}
	if res.Kept.Scan.Lines != res.Scan.Lines || res.Kept.Scan.Pages != res.Scan.Pages {
		t.Errorf("kept scan %+v, scan %+v", res.Kept.Scan, res.Scan)
	}
}
