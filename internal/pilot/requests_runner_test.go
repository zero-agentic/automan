package pilot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestRecordedRunner records what the fake service receives from a whole
// task, as TestRecordedRequests does for the models alone: it guards what
// the loop adds to each request (the results of the calls, its own text,
// the guides, the person's messages and pictures) and what it carries
// from one stretch of a task to the next. The task goes through a first
// screen with a guide, a message of the person's in the middle of it, a
// reply with no calls and the request after it failing, Continue with
// two calls after the call that finishes, and Continue again.
//
// The system prompt and the tools, which the code around the loop writes,
// are left out of the recording, and so is the time the first message
// holds.
func TestRecordedRunner(t *testing.T) {
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) { recordRunner(t, k) })
	}
}

var timeLine = regexp.MustCompile(`It is [^"\\]* on their computer\.`)

func recordRunner(t *testing.T, k kind) {
	h := newHarness(t)
	cfg := k.cfg(anthropicURL)
	if k.responses {
		h.r.opt.APIs.setResponses(cfg.llm())
	}
	say := func(a answer) any { return json.RawMessage(k.reply(a).body) }
	observe := map[string]any{"screenshot": true}
	args := func(v any) string { return mustJSON(v) }
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return say(answer{think: "Open it.", calls: []acall{{id: "call_1", name: "phone_launch", args: args(map[string]any{"app": "Calculator"})}}})
		},
		func(string, *http.Request) any {
			if _, err := h.r.Steer("pixel", "Use the dark theme."); err != nil {
				t.Error(err)
			}
			return say(answer{text: "Now look.", calls: []acall{{id: "call_2", name: "phone_observe", args: args(observe)}}})
		},
		func(string, *http.Request) any {
			return say(answer{calls: []acall{
				{id: "call_3", name: "phone_observe", args: args(observe)},
				{id: "call_3b", name: "phone_observe", args: args(map[string]any{"screenshot": false})},
			}})
		},
		func(string, *http.Request) any { return say(answer{text: "I am looking."}) },
		func(string, *http.Request) any {
			return apiFailure{status: http.StatusBadRequest, body: `{"error":{"message":"bad request"}}`}
		},
		func(string, *http.Request) any {
			return say(answer{calls: []acall{
				{id: "call_6", name: "phone_observe", args: args(observe)},
				{id: "call_6b", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Looked."})},
				{id: "call_6c", name: "phone_observe"},
			}})
		},
		func(string, *http.Request) any {
			return say(answer{calls: []acall{{id: "call_7", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Again."})}}})
		},
	}
	if err := h.r.StartWith(cfg, "pixel", "Open Calculator & look at it", Extra{Images: []Image{{Data: png.Data, MIME: png.MIME}}}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Error || !st.Continuable {
		t.Fatalf("status: %+v", st)
	}
	for i, text := range []string{"Go on <please>.", "One more thing."} {
		if err := h.r.Continue("pixel", text); err != nil {
			t.Fatalf("continue %d: %v", i+1, err)
		}
		if st := h.wait(t); st.End != Done {
			t.Fatalf("status after continue %d: %+v", i+1, st)
		}
	}

	reqs := h.api.requests()
	if len(reqs) != 7 {
		t.Fatalf("%d requests", len(reqs))
	}
	var out strings.Builder
	for i, r := range reqs {
		fmt.Fprintf(&out, "=== request %d\nPOST %s\n", i+1, r.path)
		var names []string
		for name := range r.header {
			if !slices.Contains(ignoredHeaders, name) {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		for _, name := range names {
			fmt.Fprintf(&out, "%s: %s\n", name, strings.ReplaceAll(strings.Join(r.header[name], ", "), testKey, "<KEY>"))
		}
		if strings.Contains(r.raw, testKey) {
			t.Errorf("request %d: the key is in the body", i+1)
		}
		body := timeLine.ReplaceAllString(r.raw, "It is <time> on their computer.")
		fmt.Fprintf(&out, "\n%s\n\n", prettyJSON(t, leaveOut(t, []byte(body))))
	}
	compareGolden(t, goldenDir+"/runner-"+k.name+".txt", out.String())
}

// leaveOut is a request's body without the system prompt and the tools,
// which change with the prompt and the tools' descriptions, not with the
// loop: they become a line saying what they were.
func leaveOut(t *testing.T, data []byte) []byte {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for first := true; dec.More(); first = false {
		kt, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		key := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		switch key {
		case "system", "instructions":
			v = json.RawMessage(`"<system prompt>"`)
		case "tools":
			var list []json.RawMessage
			if json.Unmarshal(v, &list) != nil {
				break
			}
			v = json.RawMessage(fmt.Sprintf(`"<%d tools>"`, len(list)))
		case "messages":
			var list []json.RawMessage
			if json.Unmarshal(v, &list) != nil || len(list) == 0 {
				break
			}
			var m struct{ Role string }
			if json.Unmarshal(list[0], &m) == nil && m.Role == "system" {
				list[0] = json.RawMessage(`{"role":"system","content":"<system prompt>"}`)
			}
			v = jsonAsIs(list)
		}
		if !first {
			out.WriteByte(',')
		}
		out.Write(jsonAsIs(key))
		out.WriteByte(':')
		out.Write(v)
	}
	out.WriteByte('}')
	return out.Bytes()
}

// jsonAsIs is v in JSON with <, > and & as they are.
func jsonAsIs(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}
