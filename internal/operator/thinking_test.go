package operator

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/gateway"
)

// toolThoughts are the tool steps of st's log with their thinking.
func toolThoughts(st Status) []string {
	var out []string
	for _, x := range st.Log {
		if x.Tool != gateway.PersonStep {
			out = append(out, x.Tool+": "+x.Thinking)
		}
	}
	return out
}

// A step keeps the thinking of the answer that made it, on the answer's
// first call, live and as a Runner made over the same folders reads the
// conversation back; thinking the service hid shows nothing.
func TestStepThinkingAfterARestart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h := restartHarness(t, data, dir)
	h.api.turns = []turn{
		func(string, *http.Request) any {
			return message("tool_use", 100, thinking("Dinely should be on the home screen."), say("Opening Dinely."),
				use("t1", "phone_launch", map[string]any{"app": "Dinely"}), use("t2", "phone_observe", map[string]any{}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, map[string]any{"type": "redacted_thinking", "data": "RmFrZSByZWRhY3RlZA=="},
				use("t3", "phone_observe", map[string]any{}))
		},
		finishes("Opened."),
	}
	live := h.run(t, Config{Provider: providers.Anthropic}, "Open Dinely")
	h.r.Close()
	got := reopened(t, data, dir, live.ID)
	want := []string{"phone_launch: Dinely should be on the home screen.", "phone_observe: ", "phone_observe: "}
	for name, st := range map[string]Status{"live": live, "read back": got} {
		if th := toolThoughts(st); !slices.Equal(th, want) {
			t.Errorf("%s: %q\nwant %q", name, th, want)
		}
	}
	if i := slices.IndexFunc(got.Log, func(x Step) bool { return x.Tool == "phone_launch" }); i < 0 || got.Log[i].Note != "Opening Dinely." {
		t.Errorf("read back: %+v", got.Log)
	}
}

// A step's thinking loses what the model typed into a password field, live
// and read back, as the transcript does.
func TestStepThinkingHoldsNoTypedSecret(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h := restartHarness(t, data, dir)
	if err := h.g.Policy().SetVirtualCredentials(true); err != nil {
		t.Fatal(err)
	}
	h.dev.SetVirtual(true)
	eventually(t, "the phone is virtual", func() bool { return len(h.g.Devices()) > 0 && h.g.Devices()[0].Info.Virtual })
	pw := modelPassword
	h.api.turns = []turn{
		calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"})),
		func(last string, _ *http.Request) any {
			return message("tool_use", 100, use("t2", "phone_tap", map[string]any{"ref": refOf(t, last, "Account")}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 100, thinking("I will type the password "+pw+" now."),
				use("t3", "phone_type", map[string]any{"ref": refOf(t, last, "Password"), "text": pw}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, thinking("Typed "+pw+"; signing in next."), use("t4", "phone_observe", map[string]any{}))
		},
		finishes("Signed in."),
	}
	live := h.run(t, Config{Provider: providers.Anthropic}, "Sign in to Dinely")
	h.r.Close()
	got := reopened(t, data, dir, live.ID)
	for name, st := range map[string]Status{"live": live, "read back": got} {
		th := strings.Join(toolThoughts(st), "\n")
		if strings.Contains(th, "Hunter2") {
			t.Errorf("%s holds the password: %q", name, th)
		}
	}
	if th := strings.Join(toolThoughts(live), "\n"); !strings.Contains(th, "; signing in next.") {
		t.Errorf("live: %q", th)
	}
}
