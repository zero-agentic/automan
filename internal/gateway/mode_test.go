package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/fake"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// asked runs call and allows the approval it opens, if it opens one; it
// reports whether one opened.
func asked(t *testing.T, g *Gateway, call func() *Result) (bool, *Result) {
	t.Helper()
	done := make(chan *Result, 1)
	go func() { done <- call() }()
	stop := make(chan struct{})
	defer close(stop)
	select {
	case res := <-done:
		return false, res
	case n := <-needCh(g, stop):
		if err := g.Decide(n.ID, AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
	}
	return true, <-done
}

// gatewayAsk is one of the gateway's own asks. open starts a task in a
// gateway of its own (opts applied) with its agent in mode m and returns
// the call, which takes an approval_id.
type gatewayAsk struct {
	name string
	rule string
	kind askKind
	open func(t *testing.T, m policy.Mode, opts ...func(*Options)) (*Gateway, *Session, func(id string) *Result)
}

type askKind int

const (
	askAct  askKind = iota // Read only refuses it
	askRead                // Read only asks too
	askNone                // Read only refuses it, other modes do not ask
)

func gatewayAsks() []gatewayAsk {
	ctx := context.Background()
	setMode := func(t *testing.T, g *Gateway, m policy.Mode) {
		t.Helper()
		if err := g.SetAgentMode(agent.Name, m); err != nil {
			t.Fatal(err)
		}
	}
	extra := func(call func(s *Session, id string) *Result) func(*testing.T, policy.Mode, ...func(*Options)) (*Gateway, *Session, func(string) *Result) {
		return func(t *testing.T, m policy.Mode, opts ...func(*Options)) (*Gateway, *Session, func(string) *Result) {
			x := newExtraDev("pixel", "Pixel 9")
			x.pkgs = map[string]driver.Package{"tool": {ID: "com.example.tool", Name: "Tool", Version: "1.0"}}
			g := newExtraGateway(t, x, opts...)
			setMode(t, g, m)
			s, _ := connect(t, g, "Try the build")
			putFile(t, g, "tool.apk", "tool")
			writeLocal(t, g.FilesDir("pixel"), "notes.txt", "n", time.Now())
			return g, s, func(id string) *Result { return call(s, id) }
		}
	}
	return []gatewayAsk{
		{"settings", settingsRule, askAct, extra(func(s *Session, id string) *Result {
			return s.Device(ctx, DeviceRequest{Appearance: "dark", ApprovalID: id})
		})},
		{"launch in Japanese", settingsRule, askAct, extra(func(s *Session, id string) *Result {
			return s.Act(ctx, Call{ApprovalID: id}, Action{Tool: "launch", App: "Settings", Language: "ja"})
		})},
		{"push", filesRule, askAct, extra(func(s *Session, id string) *Result {
			return s.Files(ctx, FilesRequest{Action: "push", Paths: []string{"notes.txt"}, ApprovalID: id})
		})},
		{"upload", filesRule, askNone, extra(func(s *Session, id string) *Result { return upload(s, "cat.png", "meow", false) })},
		{"install", policy.RuleInstall, askAct, extra(func(s *Session, id string) *Result {
			return s.App(ctx, AppRequest{Action: "install", Paths: []string{"tool.apk"}, ApprovalID: id})
		})},
		{"clear", policy.RuleClear, askAct, extra(func(s *Session, id string) *Result {
			return s.App(ctx, AppRequest{Action: "clear", App: "Dinely", ApprovalID: id})
		})},
		{"uninstall", policy.RuleUninstall, askAct, extra(func(s *Session, id string) *Result {
			return s.App(ctx, AppRequest{Action: "uninstall", App: "Dinely", ApprovalID: id})
		})},
		{"logs", policy.RuleAppLogs, askRead, func(t *testing.T, m policy.Mode, opts ...func(*Options)) (*Gateway, *Session, func(string) *Result) {
			g, _ := newLogsGateway(t, opts...)
			setMode(t, g, m)
			s, _ := connect(t, g, "Test Crash Test")
			return g, s, func(id string) *Result { return s.Logs(ctx, LogsRequest{App: "Crash Test", ApprovalID: id}) }
		}},
		{"traffic", RuleTraffic, askRead, func(t *testing.T, m policy.Mode, opts ...func(*Options)) (*Gateway, *Session, func(string) *Result) {
			np := &addrProvider{Provider: fake.NewProvider(fake.NewDevice("pixel", "Pixel 9"))}
			np.setAddrs(loopback)
			o := trafficOptions(t, np, t.TempDir())
			for _, f := range opts {
				f(&o)
			}
			g, err := newGateway(o)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { g.Close() })
			if err := g.SetTraffic("pixel", true); err != nil {
				t.Fatal(err)
			}
			setMode(t, g, m)
			s, _ := connect(t, g, "Look at requests")
			waitUntil(t, "the proxy", func() bool { st, _ := g.TrafficSetup("pixel"); return len(st.Proxies) == 1 })
			return g, s, func(id string) *Result { return s.Traffic(ctx, TrafficRequest{ApprovalID: id}) }
		}},
		{"recordings", recordingsRule, askRead, func(t *testing.T, m policy.Mode, opts ...func(*Options)) (*Gateway, *Session, func(string) *Result) {
			g, s, _ := recordedTask(t, false, opts...)
			setMode(t, g, m)
			return g, s, func(id string) *Result {
				return s.Release(ctx, ReleaseRequest{Summary: "Done.", Export: true, ApprovalID: id})
			}
		}},
	}
}

// The gateway's own asks follow the mode: Read only refuses them but
// reads, which ask, Rules and Auto ask, and Full access runs them with a
// line that says so.
func TestGatewayAsksPerMode(t *testing.T) {
	for _, c := range gatewayAsks() {
		for _, m := range policy.Modes {
			t.Run(c.name+"/"+string(m), func(t *testing.T) {
				g, s, call := c.open(t, m)
				ok, res := asked(t, g, func() *Result { return call("") })
				switch {
				case m == policy.ModeReadOnly && c.kind != askRead:
					if ok || res.Status != StatusBlocked || res.Rule != policy.RuleReadOnly {
						t.Errorf("asked %v, %+v", ok, res)
					}
				case c.kind == askNone:
					if ok || res.IsError() {
						t.Errorf("asked %v, %+v", ok, res)
					}
				case m == policy.ModeFull:
					lifted := slices.ContainsFunc(taskSteps(g, s), func(st StepView) bool {
						return strings.HasSuffix(st.Text, "\nFull access: “"+c.rule+"” not asked")
					})
					if ok || res.IsError() || !lifted {
						t.Errorf("asked %v, %+v, lifted line %v", ok, res, lifted)
					}
				default:
					if !ok || res.IsError() {
						t.Errorf("asked %v, %+v", ok, res)
					}
				}
			})
		}
	}
}

// A call with the approval_id of an approval still open waits on it after
// the mode loosened, as the card stays open.
func TestRetryWaitsAfterTheModeLoosened(t *testing.T) {
	for _, c := range gatewayAsks() {
		if c.kind == askNone {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			g, _, call := c.open(t, policy.ModeRules, func(o *Options) { o.MaxBlock = 20 * time.Millisecond })
			res := call("")
			mustStatus(t, res, StatusPending)
			if err := g.SetAgentMode(agent.Name, policy.ModeFull); err != nil {
				t.Fatal(err)
			}
			again := call(res.ApprovalID)
			if again.Status != StatusPending || again.ApprovalID != res.ApprovalID || len(g.Needs()) != 1 {
				t.Fatalf("%+v, %d approvals", again, len(g.Needs()))
			}
		})
	}
}

// A payment under Full access runs, and its step says what was not asked;
// the connection names the mode.
func TestLiftedLine(t *testing.T) {
	g, _ := newTestGateway(t)
	if err := g.SetAgentMode(agent.Name, policy.ModeFull); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Lunch")
	mustStatus(t, tap(s, ref(t, toCart(t, s), "Place order · $12.80")), StatusSettled)
	steps := taskSteps(g, s)
	if steps[0].Text != "Connected to Pixel 9 for “Lunch” in Full access" {
		t.Errorf("connect step %q", steps[0].Text)
	}
	if last := steps[len(steps)-1].Text; last != "Tapped “Place order · $12.80”\nFull access: “Payments” not asked" {
		t.Errorf("step %q", last)
	}
}

// phone_connect read_only narrows the task below any mode, and connecting
// again without it never widens the task.
func TestReadOnlyOnlyNarrows(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	if err := g.SetAgentMode(agent.Name, policy.ModeFull); err != nil {
		t.Fatal(err)
	}
	s := g.OpenSession(agent)
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Look", ReadOnly: true}), StatusSettled)
	res := tap(s, ref(t, toCart(t, s), "Place order · $12.80"))
	if res.Status != StatusBlocked || res.Rule != policy.RuleReadOnly || !strings.Contains(res.Message, "as the agent asked") {
		t.Fatalf("pay in a read-only task under Full access: %+v", res)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Look"}), StatusSettled)
	if ts := g.Tasks(); len(ts) != 1 || ts[0].Mode != policy.ModeReadOnly || ts[0].ModeFrom != policy.ModeFromTask {
		t.Fatalf("tasks after connecting again: %+v", ts)
	}
}

// A mode change is a step; an open approval the new mode refuses is
// withdrawn, and the agent hears why. One it allows stays open.
func TestModeChangeWithdrawsApprovals(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 20 * time.Millisecond })
	s, _ := connect(t, g, "Lunch")
	place := ref(t, toCart(t, s), "Place order · $12.80")
	res := tap(s, place)
	mustStatus(t, res, StatusPending)

	if err := g.SetAgentMode(agent.Name, policy.ModeFull); err != nil {
		t.Fatal(err)
	}
	if len(g.Needs()) != 1 {
		t.Fatalf("Full access withdrew the approval: %+v", g.Needs())
	}
	if err := g.SetAgentMode(agent.Name, policy.ModeReadOnly); err != nil {
		t.Fatal(err)
	}
	if len(g.Needs()) != 0 {
		t.Fatalf("Read only left the approval open: %+v", g.Needs())
	}
	res = s.Act(ctx, Call{ApprovalID: res.ApprovalID}, Action{Tool: "tap", Ref: place})
	if res.Status != StatusDenied || res.Rule != policy.RuleReadOnly || !strings.Contains(res.Message, "The person changed the mode to Read only.") {
		t.Fatalf("the agent's answer: %+v", res)
	}
	var texts []string
	for _, st := range taskSteps(g, s) {
		texts = append(texts, st.Text+" ["+st.Status+"]")
	}
	got := strings.Join(texts, "\n")
	for _, want := range []string{
		"Changed the mode to Full access [settled]",
		"Changed the mode to Read only [settled]",
		"\nThe person changed the mode to Read only. [approval_denied]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the steps:\n%s", want, got)
		}
	}
	if ts := g.Tasks(); ts[0].Mode != policy.ModeReadOnly || ts[0].ModeFrom != policy.ModeFromAgent {
		t.Errorf("task %+v", ts[0])
	}
}

// phone_connect's result names the task's mode and where the person sets
// it.
func TestConnectNamesTheMode(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name     string
		agent    policy.Mode
		session  policy.Mode
		readOnly bool
		want     string
	}{
		{"default", "", "", false, "This task runs in Rules, the default mode in Automan's Settings › Safety"},
		{"agent", policy.ModeFull, "", false, "This task runs in Full access, which the person chose for you in Automan's Settings › Agents: nothing asks"},
		{"conversation", policy.ModeFull, policy.ModeAuto, false, "This task runs in Auto, which the person chose for this conversation in Automan"},
		{"read_only", policy.ModeFull, policy.ModeAuto, true, "This task is read-only, as you asked with read_only"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, _ := newTestGateway(t)
			if err := g.SetAgentMode(agent.Name, c.agent); err != nil {
				t.Fatal(err)
			}
			info := agent
			if c.session != "" {
				info.ModeOf = func() policy.Mode { return c.session }
			}
			s := g.OpenSession(info)
			t.Cleanup(s.Close)
			res := s.Connect(ctx, ConnectRequest{Task: "Look", ReadOnly: c.readOnly})
			mustStatus(t, res, StatusSettled)
			if !strings.Contains(res.Message, c.want) || !strings.Contains(res.Message, "Only the person changes the mode.") {
				t.Errorf("message %q", res.Message)
			}
		})
	}
}

// Read only refuses a commit that only an element under the finger shows,
// such as text only OCR reads on a web view, tapped by coordinates.
func TestReadOnlyRefusesCommitsUnderTheFinger(t *testing.T) {
	ctx := context.Background()
	for _, label := range []string{"Delete", "Send", "删除"} {
		t.Run(label, func(t *testing.T) {
			base := demo.NewDevice("pixel", "Pixel 9", driver.Android)
			base.Show("settings") // nothing in the tree below y=772
			dev := &readerDev{Device: base, reads: true}
			dev.text(label, screen.Rect{X: 100, Y: 900, W: 400, H: 60})
			g := newDevGateway(t, base, dev)
			if err := g.SetAgentMode(agent.Name, policy.ModeReadOnly); err != nil {
				t.Fatal(err)
			}
			s, _ := connect(t, g, "Look")
			res := s.Act(ctx, Call{}, Action{Tool: "tap", Point: &screen.Point{X: 300, Y: 930}})
			if res.Status != StatusBlocked || res.Rule != policy.RuleReadOnly || !strings.Contains(res.Message, "commits something") {
				t.Fatalf("%+v", res)
			}
		})
	}
}

// When the element tapped and the text under the finger both ask, every
// ask counts: Auto lifts the person's rule on the app but still asks about
// the payment only the text shows.
func TestAsksUnderTheFingerJoin(t *testing.T) {
	ctx := context.Background()
	base := demo.NewDevice("pixel", "Pixel 9", driver.Android)
	base.Show("settings")
	dev := &readerDev{Device: base, reads: true}
	dev.text("Pay ¥5,527.07", screen.Rect{X: 100, Y: 900, W: 400, H: 60})
	g := newDevGateway(t, base, dev)
	if err := g.policy.SetFileRules(g.policy.FileRules(), []policy.Rule{{Name: "Settings app", Decision: policy.Ask,
		Match: policy.Match{App: policy.StringList{"com.android.settings"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := g.SetAgentMode(agent.Name, policy.ModeAuto); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Look at the bill")
	go func() {
		n := waitNeed(t, g)
		g.Decide(n.ID, Deny, "")
	}()
	res := s.Act(ctx, Call{}, Action{Tool: "tap", Point: &screen.Point{X: 300, Y: 930}})
	if res.Status != StatusDenied || res.Rule != policy.RulePayments {
		t.Fatalf("%+v", res)
	}
}

// An approved step names the ask its mode lifted: in Auto the person
// allows the payment, and the step says their rule did not ask.
func TestApprovedStepNamesWhatTheModeLifted(t *testing.T) {
	g, _ := newTestGateway(t)
	if err := g.policy.SetFileRules(g.policy.FileRules(), []policy.Rule{{Name: "Dinely orders", Decision: policy.Ask,
		Match: policy.Match{App: policy.StringList{"Dinely"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := g.SetAgentMode(agent.Name, policy.ModeAuto); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Lunch")
	place := ref(t, toCart(t, s), "Place order · $12.80")
	ok, res := asked(t, g, func() *Result { return tap(s, place) })
	mustStatus(t, res, StatusSettled)
	steps := taskSteps(g, s)
	if last := steps[len(steps)-1].Text; !ok || last != "Tapped “Place order · $12.80”\nAuto: “Dinely orders” not asked" {
		t.Errorf("asked %v, step %q", ok, last)
	}
}
