package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// An app that draws its own search box shows only its placeholder (Xianyu,
// GitHub issue #76): typing by its ref taps it and types, read-only mode
// included, while other text still is no field.
func TestTypeIntoSearchPlaceholder(t *testing.T) {
	g, dev := newTestGateway(t)
	ctx := context.Background()
	s, _ := connect(t, g, "Search")
	dev.Show("settings")
	dev.SetOverlay([]screen.Element{
		{Role: screen.RoleText, Label: "搜索宝贝/帖子/用户", Source: screen.SourceTree, Bounds: screen.Rect{X: 120, Y: 160, W: 700, H: 80}},
	})
	if err := g.SetAgentMode(agent.Name, policy.ModeReadOnly); err != nil {
		t.Fatal(err)
	}
	obs := s.Observe(ctx, ObserveRequest{})
	before := len(dev.Inputs())
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, obs, "搜索宝贝/帖子/用户"), Text: "奥特曼"}), StatusSettled)
	ins := dev.Inputs()[before:]
	if len(ins) != 2 || ins[0].Kind != "tap" || ins[1].Kind != "type" || ins[1].Text != "奥特曼" {
		t.Fatalf("inputs %+v", ins)
	}
	res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, s.Observe(ctx, ObserveRequest{}), "Wi-Fi"), Text: "x"})
	if res.Error != ErrInvalidArgument {
		t.Fatalf("typing into a switch: %+v", res)
	}
}

// An agent the person set to Read only types into a search box that only
// its place names, as Pinduoduo's (GitHub issue #156), and nowhere else;
// the refusal and the task card say the mode is the agent's, which
// Settings › Agents changes.
func TestAgentReadOnlySearchBox(t *testing.T) {
	g, dev := newTestGateway(t)
	ctx := context.Background()
	if err := g.SetAgentMode(agent.Name, policy.ModeReadOnly); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Find a thermos")
	if ts := g.Tasks(); len(ts) != 1 || ts[0].Mode != policy.ModeReadOnly || ts[0].ModeFrom != policy.ModeFromAgent {
		t.Fatalf("tasks %+v", ts)
	}
	cart := toCart(t, s)
	res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, cart, "Note for the restaurant"), Text: "hi"})
	mustStatus(t, res, StatusBlocked)
	if res.Rule != policy.RuleReadOnly || !strings.Contains(res.Message, "set this agent to Read only") ||
		!strings.Contains(res.Message, "Settings › Agents") || strings.Contains(res.Message, "Settings › Safety") {
		t.Fatalf("refusal %+v", res)
	}

	dev.Show("settings")
	dev.SetOverlay([]screen.Element{
		{Role: screen.RoleInput, Label: "羽绒服女冬季", ID: "com.xunmeng.pinduoduo:id/pdd", Source: screen.SourceTree,
			Bounds: screen.Rect{X: 216, Y: 120, W: 564, H: 84}, States: []string{screen.StateEditable}},
		{Role: screen.RoleButton, Label: "搜索", Source: screen.SourceTree, Bounds: screen.Rect{X: 900, Y: 120, W: 168, H: 84}},
	})
	obs := s.Observe(ctx, ObserveRequest{})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, obs, "羽绒服女冬季"), Text: "保温杯"}), StatusSettled)

	if err := g.SetAgentMode(agent.Name, ""); err != nil {
		t.Fatal(err)
	}
	if ts := g.Tasks(); len(ts) != 1 || ts[0].Mode != policy.ModeRules || ts[0].ModeFrom != policy.ModeFromDefault {
		t.Fatalf("tasks after the change %+v", ts)
	}
}

// A read-only task, which the agent of GitHub issue #281 asked for in
// phone_connect, types into Proton Mail's search box, which names nothing:
// "Close search" on its row and "Recent mail searches" below say what it
// is. Submitting the search, as the issue's call did, is a detected
// send_message in a box known only by its place, which read-only refuses
// with the bundled rules and the rule templates alike, and nothing is typed.
func TestReadOnlyTaskProtonMailSearch(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		bundled bool
		submit  Status
	}{
		{"the rule templates", false, StatusBlocked},
		{"the bundled rules", true, StatusBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opts []func(*Options)
			if tc.bundled {
				opts = append(opts, bundledRules(t))
			}
			g, dev := newTestGateway(t, opts...)
			dev.AddApp("ch.protonmail.android", "Proton Mail")
			s := g.OpenSession(agent)
			t.Cleanup(s.Close)
			mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Find the Dinely invoice", ReadOnly: true}), StatusSettled)
			mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Proton Mail"}), StatusSettled)
			dev.SetOverlay([]screen.Element{
				{Role: screen.RoleButton, Label: "Close search", Source: screen.SourceTree, Bounds: screen.Rect{X: 12, Y: 22, W: 126, H: 126}},
				{Role: screen.RoleInput, Source: screen.SourceTree, Bounds: screen.Rect{X: 150, Y: 20, W: 906, H: 126}, States: []string{screen.StateFocused}},
				{Role: screen.RoleText, Label: "Recent mail searches", Source: screen.SourceTree, Bounds: screen.Rect{X: 42, Y: 226, W: 858, H: 54}},
			})
			obs := s.Observe(ctx, ObserveRequest{})
			box := 0
			for _, e := range obs.Screen.Elements {
				if e.Role == screen.RoleInput {
					box = e.Ref
				}
			}
			if box == 0 {
				t.Fatalf("no search box on screen:\n%s", obs.Screen.Render())
			}

			before := len(dev.Inputs())
			mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Ref: box, Text: "invoice"}), StatusSettled)
			if ins := dev.Inputs()[before:]; len(ins) == 0 || ins[len(ins)-1].Kind != "type" || ins[len(ins)-1].Text != "invoice" {
				t.Fatalf("typing: inputs %+v", ins)
			}
			before = len(dev.Inputs())
			res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: box, Text: "invoice", Submit: true})
			mustStatus(t, res, tc.submit)
			if ins := dev.Inputs()[before:]; tc.submit == StatusBlocked && (res.Rule != policy.RuleReadOnly || len(ins) != 0) {
				t.Fatalf("submitting: %+v, inputs %+v", res, ins)
			}
		})
	}
}
