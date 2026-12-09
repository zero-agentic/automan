package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// In Full access an agent reads one-time codes as they are; history keeps
// them masked and covered (codes.go).
func TestFullAccessShowsCodes(t *testing.T) {
	ctx := context.Background()
	for _, m := range []policy.Mode{policy.ModeAuto, policy.ModeFull} {
		t.Run(string(m), func(t *testing.T) {
			full := m == policy.ModeFull
			g, hd, _ := shotGateway(t)
			if err := g.SetAgentMode(agent.Name, m); err != nil {
				t.Fatal(err)
			}
			s, _ := connect(t, g, "Read my messages")
			hd.Show("messages")
			hd.Notify("com.dinely", "Your Dinely code is 551234")
			res := s.Observe(ctx, ObserveRequest{Screenshot: true})
			mustStatus(t, res, StatusSettled)
			text := res.Screen.Render()
			if strings.Contains(text, "482913") != full || strings.Contains(text, "551234") != full {
				t.Fatalf("codes shown %v:\n%s", !full, text)
			}
			if res.Screenshot == nil {
				t.Fatalf("no screenshot: %s", res.Message)
			}
			if covered(res.Screenshot.At(codeRow.X, codeRow.Y)) == full {
				t.Fatalf("code covered %v in the agent's screenshot", full)
			}
			label := "Dinely: Your Dinely code is ••••••"
			if full {
				label = "Dinely: Your Dinely code is 482913"
			}
			mustStatus(t, tap(s, ref(t, res, label)), StatusSettled)

			// History keeps the masked read and covered pictures either way.
			steps := toolSteps(t, g, "Read my messages", "phone_tap")
			if len(steps) != 1 || steps[0].Before == "" {
				t.Fatalf("steps %+v", steps)
			}
			if !strings.Contains(steps[0].Text, "••••••") || strings.Contains(steps[0].Text+steps[0].Args, "482913") {
				t.Fatalf("history step %q", steps[0].Text)
			}
			img := mediaImage(t, g, steps[0].Before)
			if x, y := at(img, codeRow); !covered(img.At(x, y)) {
				t.Fatalf("code not covered in history: %v", img.At(x, y))
			}
		})
	}
}

// phone_read_list gives an agent in Full access the codes; the transcript
// of Automan's own agent keeps them masked.
func TestFullAccessReadListShowsCodes(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	pilot := AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true,
		ModeOf: func() policy.Mode { return policy.ModeFull }}
	s := g.OpenSession(pilot)
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Read my messages"}), StatusSettled)
	dev.Show("messages")
	res := s.Observe(ctx, ObserveRequest{})
	if !strings.Contains(res.Screen.Render(), "482913") {
		t.Fatalf("code not shown:\n%s", res.Screen.Render())
	}
	if res.Kept == nil || res.Kept.Screen == nil || strings.Contains(res.Kept.Screen.Render(), "482913") {
		t.Fatalf("kept: %+v", res.Kept)
	}
	res = s.ReadList(ctx, ReadListRequest{Area: &screen.Rect{X: 0, Y: 100, W: 1080, H: 800}, MaxScreens: 1})
	if res.Scan == nil {
		t.Fatalf("read_list: %+v", res)
	}
	if lines := scanText(res.Scan); !strings.Contains(lines, "482913") {
		t.Fatalf("read_list lines:\n%s", lines)
	}
	if res.Kept == nil || res.Kept.Scan == nil || strings.Contains(scanText(res.Kept.Scan), "482913") {
		t.Fatalf("kept read_list: %+v", res.Kept)
	}
}
