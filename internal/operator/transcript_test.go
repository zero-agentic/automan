package operator

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

// transcriptHarness is a harness whose Runner keeps transcripts in dir.
func transcriptHarness(t *testing.T, dir string, gopts ...func(*gateway.Options)) *harness {
	t.Helper()
	return newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir }, gopts...)
}

// files are the files under dir (a transcripts folder), with their contents.
func files(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// onlyTranscript is the one transcript under dir.
func onlyTranscript(t *testing.T, dir string) session.Info {
	t.Helper()
	briefs, err := session.List(dir, time.Time{})
	if err != nil || len(briefs) != 1 {
		t.Fatalf("transcripts in %s: %d, %v", dir, len(briefs), err)
	}
	info, err := session.Stat(briefs[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// forms are the ways text may be written in a file: as it is, escaped as
// JSON does (with and without HTML escaping, and once more inside a JSON
// string), and in base64, at each of the three alignments, whole bytes of the
// encoded text only.
func forms(s string) []string {
	out := []string{s}
	esc, _ := json.Marshal(s)
	inner := string(esc[1 : len(esc)-1])
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	out = append(out, inner, strings.TrimSpace(plain.String()[1:len(plain.String())-2]))
	twice, _ := json.Marshal(inner)
	out = append(out, string(twice[1:len(twice)-1]))
	for k := 0; k < 3; k++ {
		for _, e := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			enc := e.EncodeToString([]byte(strings.Repeat("A", k) + s))
			enc = strings.TrimRight(enc, "=")
			enc = enc[[]int{0, 2, 3}[k] : len(enc)-1]
			out = append(out, enc)
		}
	}
	return out
}

// mustNotHold fails when a file under dir holds text in any of its forms.
func mustNotHold(t *testing.T, dir, what, text string) {
	t.Helper()
	for path, b := range files(t, dir) {
		for _, f := range forms(text) {
			if bytes.Contains(b, []byte(f)) {
				t.Errorf("%s holds %s as %q:\n%s", strings.TrimPrefix(path, dir), what, f, b)
			}
		}
	}
}

func thinking(s string) map[string]any {
	return map[string]any{"type": "thinking", "thinking": s, "signature": "sig-" + strconv.Itoa(len(s))}
}

// The password the scripted model invents: the task does not hold it. It
// has characters JSON escapes in more than one way.
const modelPassword = "Hunter2<&>zq9-longer!"

// A password the task does not hold, which the model types into Dinely's
// Password field with phone_type and in a step of phone_batch, writes in its
// own words and thinking, and reads in a list, is in no file of the
// transcripts folder (the pictures' too): not as it is, nor escaped, nor in
// base64.
func TestTranscriptHoldsNoTypedSecret(t *testing.T) {
	dir := t.TempDir()
	h := transcriptHarness(t, dir)
	if err := h.g.Policy().SetVirtualCredentials(true); err != nil {
		t.Fatal(err)
	}
	h.dev.SetVirtual(true)
	eventually(t, "the phone is virtual", func() bool { return len(h.g.Devices()) > 0 && h.g.Devices()[0].Info.Virtual })
	pw := modelPassword
	var signIn int
	// A field that holds the password as a phone's tree may show it: its
	// label too, and a line that repeats it. They sit in the cart's list.
	field := screen.Element{Role: screen.RoleInput, Label: "Password, " + pw, Content: pw, Source: screen.SourceTree,
		States: []string{screen.StatePassword, screen.StateEditable}, Bounds: screen.Rect{X: 100, Y: 380, W: 800, H: 80}}
	echo := screen.Element{Role: screen.RoleText, Label: "Saved " + pw, Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 480, W: 800, H: 60}}
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, say("Opening Dinely."), use("t1", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 100, use("t2", "phone_tap", map[string]any{"ref": refOf(t, last, "Account")}))
		},
		func(last string, _ *http.Request) any {
			signIn = refOf(t, last, "Sign in")
			return message("tool_use", 100, thinking("I will type the password "+pw+" now."),
				say("Typing the password "+pw+"."), use("t3", "phone_type",
					map[string]any{"ref": refOf(t, last, "Password"), "text": pw, "intent": "Type " + pw}))
		},
		func(last string, _ *http.Request) any {
			ref := refOf(t, last, "Password")
			return message("tool_use", 100, thinking("Again "+pw), use("t4", "phone_batch", map[string]any{"steps": []map[string]any{
				{"tool": "type", "ref": ref, "text": pw, "intent": "Type " + pw},
				{"tool": "tap", "ref": signIn},
			}}))
		},
		then(func() { h.dev.Show("cart"); h.dev.SetOverlay([]screen.Element{field, echo}) },
			calls(tool("t5", "phone_observe", map[string]any{}))),
		func(last string, _ *http.Request) any {
			return message("tool_use", 100, say("Reading the list; the password is "+pw), use("t6", "phone_read_list",
				map[string]any{"ref": refOf(t, last, "Cart"), "max_screens": 1}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 100, thinking("It said "+pw), use("t7", finishName,
				map[string]any{"outcome": "done", "summary": "Signed in with " + pw}))
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Sign in to Dinely")
	if st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	live := false
	for _, r := range reqs {
		live = live || strings.Contains(r.raw, "Password, "+pw) || strings.Contains(r.raw, "Saved "+pw)
	}
	if !live {
		t.Fatal("the model never read the password from the phone: the test proves nothing")
	}
	if !strings.Contains(string(reqs[len(reqs)-1].raw), `\u003c\u0026\u003e`) && !strings.Contains(reqs[len(reqs)-1].raw, "Hunter2") {
		t.Fatal("the password is not in the live conversation")
	}

	info := onlyTranscript(t, dir)
	if !info.Ended || info.End != string(runtime.Done) || info.Turns != 7 {
		t.Fatalf("transcript: %+v", info)
	}
	mustNotHold(t, dir, "the password", pw)
	mustNotHold(t, dir, "the password's body", "Hunter2")
	mustNotHold(t, dir, "the password's tail", "zq9-longer")
	all := ""
	for _, b := range files(t, dir) {
		all += string(b)
	}
	if !strings.Contains(all, gateway.SecretMask) {
		t.Errorf("no mask in the transcript:\n%s", all)
	}
	// The calls are there, with the mask for the text.
	l, err := session.Load(info.Path, composeFor(true))
	if err != nil {
		t.Fatal(err)
	}
	typed := 0
	for _, m := range l.Snapshot.Messages {
		am, _ := m.Message.(ai.AssistantMessage)
		for _, c := range am.ToolCalls() {
			if c.Name == "phone_type" && c.Arguments["text"] == gateway.SecretMask {
				typed++
			}
			if c.Name == "phone_batch" {
				steps, _ := c.Arguments["steps"].([]any)
				step, _ := steps[0].(map[string]any)
				if step["text"] != gateway.SecretMask || strings.Contains(step["intent"].(string), "Hunter2") {
					t.Errorf("batch steps: %v", steps)
				}
				typed++
			}
		}
		// A turn that held it keeps no reasoning: its signatures were for
		// the turn as it was.
		if m.Kind == "assistant" && slices.ContainsFunc(am.Content, func(c ai.Content) bool { _, ok := c.(ai.ThinkingContent); return ok }) &&
			strings.Contains(fmt.Sprint(am.ToolCalls()), gateway.SecretMask) {
			t.Errorf("a masked turn keeps its reasoning: %+v", am.Content)
		}
	}
	if typed < 2 {
		t.Errorf("the typing calls with the mask: %d", typed)
	}
}

// base64Run is a long run of base64, as a picture's bytes are in a request.
var base64Run = regexp.MustCompile(`[A-Za-z0-9+/]{120,}={0,2}`)

// A transcript is written beside the task and changes nothing the model
// reads: the requests of a task that goes through Continue twice are those
// of the recording that keeps none (the goldens). No picture of the phone is
// in a transcript, only those the person shared, as files.
func TestTranscriptsChangeNoRequest(t *testing.T) {
	for _, k := range runnerKinds {
		t.Run(k.name, func(t *testing.T) {
			dir := t.TempDir()
			h := transcriptHarness(t, dir)
			recordRunnerOn(t, k, h)

			info := onlyTranscript(t, dir)
			if !info.Ended || info.End != string(runtime.Done) || info.Header.Ref == "" {
				t.Fatalf("transcript: %+v", info)
			}
			shared := []byte{0x89, 'P', 'N', 'G', 4, 5}
			// The one shared with the task, and the one with the message in the
			// middle of it, kept once from when it waited to when it was read.
			want := map[string][]byte{"1.png": shared, "2.png": {0x89, 'P', 'N', 'G', 6, 7}}
			pics := 0
			for path, b := range files(t, dir) {
				if strings.HasSuffix(path, ".jsonl") {
					continue
				}
				pics++
				if !bytes.Equal(b, want[filepath.Base(path)]) {
					t.Errorf("%s: %q", path, b)
				}
			}
			if pics != len(want) {
				t.Errorf("%d pictures kept, want the %d the person shared", pics, len(want))
			}
			// What the model was sent as pictures is in no line.
			seen := 0
			for _, r := range h.api.requests() {
				for _, run := range base64Run.FindAllString(r.raw, -1) {
					seen++
					mustNotHold(t, dir, "a picture", run[:100])
				}
			}
			if seen == 0 && k.name == "anthropic" {
				t.Fatal("no picture in the requests: the test proves nothing")
			}
			mustNotHold(t, dir, "the shared picture", base64.StdEncoding.EncodeToString(shared))
			l, err := session.Load(info.Path, composeFor(true))
			if err != nil {
				t.Fatal(err)
			}
			first := l.Snapshot.Messages[0]
			if first.Kind != kindTask || len(first.Images()) != 1 || !bytes.Equal(first.Images()[0].Data, shared) {
				t.Errorf("first message: %+v", first)
			}
			var results, said, resumes int
			for _, m := range l.Snapshot.Messages {
				switch m.Kind {
				case agent.KindToolResult:
					results++
					if len(m.Images()) > 0 {
						t.Errorf("a result with a picture: %+v", m)
					}
				case agent.KindSaid:
					said++
				case kindResume:
					resumes++
				}
			}
			if results == 0 || said != 3 || resumes != 2 {
				t.Errorf("%d results, %d said, %d resume messages", results, said, resumes)
			}
		})
	}
}

// transcriptLines are the lines of the one transcript under dir, decoded.
func transcriptLines(t *testing.T, dir string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for path, b := range files(t, dir) {
		if !strings.HasSuffix(path, ".jsonl") {
			continue
		}
		for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			var m map[string]any
			if err := json.Unmarshal(line, &m); err != nil {
				t.Fatalf("%s: %v: %s", path, err, line)
			}
			out = append(out, m)
		}
	}
	return out
}

// What the model has been given, and what it answered and was answered, is
// in the file before the next request goes out.
func TestTranscriptIsOnDiskBeforeTheNextRequest(t *testing.T) {
	dir := t.TempDir()
	h := transcriptHarness(t, dir)
	check := func(n int) {
		var types []string
		for _, m := range transcriptLines(t, dir) {
			if m["type"] == session.TypeMessage {
				types = append(types, m["kind"].(string))
			} else {
				types = append(types, m["type"].(string))
			}
		}
		// transcript, then per request: the first message and the mode
		// note, or the results, and a send; each earlier turn has its
		// assistant message and its result.
		want := []string{"transcript", "task", "mode", "send"}
		for i := 1; i <= n; i++ {
			want = append(want, "assistant", "tool_result", "send")
		}
		if strings.Join(types, " ") != strings.Join(want, " ") {
			t.Errorf("at request %d the transcript has\n%v\nwant\n%v", n+1, types, want)
		}
	}
	turn := func(n int, t turn) func(string, *http.Request) any {
		return func(last string, r *http.Request) any {
			check(n)
			return t(last, r)
		}
	}
	h.api.turns = []func(string, *http.Request) any{
		turn(0, calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"}))),
		turn(1, calls(tool("t2", "phone_observe", map[string]any{}))),
		turn(2, finishes("Done.")),
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Look at Dinely"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
}

// A password a phone shows in a field, as it does the first screen of a
// task, is in the model's first message and not in the transcript's.
func TestTranscriptKeepsTheFirstScreenWithoutAField(t *testing.T) {
	dir := t.TempDir()
	h := transcriptHarness(t, dir)
	pw := modelPassword
	h.dev.SetOverlay([]screen.Element{{Role: screen.RoleInput, Label: "Password, " + pw, Content: pw, Source: screen.SourceTree,
		States: []string{screen.StatePassword, screen.StateEditable}, Bounds: screen.Rect{X: 100, Y: 1300, W: 800, H: 80}}})
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "Password, "+pw) {
				t.Errorf("the model's first screen:\n%s", last)
			}
			return calls(tool("t1", "phone_observe", map[string]any{}))(last, nil)
		},
		finishes("Done."),
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Look at the screen"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	mustNotHold(t, dir, "the password", pw)
	all := ""
	for _, b := range files(t, dir) {
		all += string(b)
	}
	if !strings.Contains(all, "Password, "+gateway.SecretMask) {
		t.Errorf("the first screen is not in the transcript:\n%s", all)
	}
}

// The person stopping the task is the task's end.
func TestTranscriptEndsWhenThePersonStops(t *testing.T) {
	dir := t.TempDir()
	h := transcriptHarness(t, dir)
	h.api.turns = []func(string, *http.Request) any{
		then(func() { stopPhone(h.r, "pixel") }, calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"}))),
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Open Dinely"); st.End != runtime.Stopped {
		t.Fatalf("status: %+v", st)
	}
	info := onlyTranscript(t, dir)
	if !info.Ended || info.End != string(runtime.Stopped) {
		t.Fatalf("transcript: %+v", info)
	}
}

// A call whose result never got a kept form (it failed, or a Stop cut it off
// while it typed) is written as if it was secret: the typed text is the
// mask, for phone_type and for the type steps of a phone_batch (and the taps
// after one, which may press a passcode keypad, by place or by its text).
func TestTranscriptMasksACallWithoutAKeptForm(t *testing.T) {
	const code = "482913"
	tr, err := session.Create(t.TempDir(), session.Header{Agent: operatorName, Ref: "t_1", Words: "sign in", Meta: meta{Device: "pixel"}.raw()})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	rec := newRedactor()
	write := writeRedacted(t, rec, tr)

	turn := func(id string, calls ...ai.ToolCall) {
		write(agent.Message{ID: "a" + id, Kind: agent.KindAssistant, Message: ai.AssistantMessage{Content: contentOf(calls)}})
		for _, call := range calls {
			write(agent.Message{ID: "r" + call.ID, Kind: agent.KindToolResult,
				Message: ai.ToolResult(call.ID, call.Name, "error: internal\ncontext canceled", true)})
		}
	}
	turn("1", ai.ToolCall{ID: "c1", Name: "phone_type", Arguments: map[string]any{"ref": 7.0, "text": code}})
	turn("2", ai.ToolCall{ID: "c2", Name: "phone_batch", Arguments: map[string]any{"steps": []any{
		map[string]any{"tool": "tap", "ref": 3.0},
		map[string]any{"tool": "type", "text": code + "9"},
		map[string]any{"tool": "tap", "ref": 4.0},
		map[string]any{"tool": "tap", "find": "7", "role": "button"},
	}}})

	b, err := os.ReadFile(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), code) {
		t.Fatalf("the typed text is in the transcript:\n%s", b)
	}
	var typed, batch ai.ToolCall
	l, err := session.Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range l.Snapshot.Messages {
		am, _ := m.Message.(ai.AssistantMessage)
		for _, call := range am.ToolCalls() {
			switch call.ID {
			case "c1":
				typed = call
			case "c2":
				batch = call
			}
		}
	}
	if typed.Arguments["text"] != gateway.SecretMask {
		t.Errorf("phone_type args %v", typed.Arguments)
	}
	steps, _ := batch.Arguments["steps"].([]any)
	if len(steps) != 4 || steps[1].(map[string]any)["text"] != gateway.SecretMask || steps[0].(map[string]any)["ref"] == nil ||
		steps[2].(map[string]any)["ref"] != nil || steps[3].(map[string]any)["find"] != nil || steps[3].(map[string]any)["role"] != nil {
		t.Errorf("phone_batch steps %v", steps)
	}
	if got := rec.secrets; len(got) != 2 {
		t.Errorf("secrets %v", got)
	}
}

// A message Automan writes for the model (the first screen of a resume, a
// guide, a note, a nudge, a summary) holds no secret in the transcript; the
// person's own words stay as they wrote them.
func TestTranscriptScrubsAutomansOwnMessages(t *testing.T) {
	const word = "hunter22"
	tr, err := session.Create(t.TempDir(), session.Header{Agent: operatorName, Ref: "t_1", Words: "sign in", Meta: meta{Device: "pixel"}.raw()})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	rec := newRedactor()
	rec.addSecret(secret.NewValue("Password", word))
	write := writeRedacted(t, rec, tr)
	kinds := []agent.Kind{kindResume, kindGuide, kindNote, kindNudge, agent.KindSummary, agent.KindSaid}
	for _, k := range kinds {
		write(agent.Message{ID: "m" + string(k), Kind: k, Message: ai.UserText("the password is " + word)})
	}
	l, err := session.Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[agent.Kind]string{}
	for _, m := range l.Snapshot.Messages {
		got[m.Kind] = m.Text()
	}
	for _, k := range kinds {
		want := "the password is " + "🔒Password"
		if k == agent.KindSaid {
			want = "the password is " + word
		}
		if got[k] != want {
			t.Errorf("%s: %q, want %q", k, got[k], want)
		}
	}
}

// writeRedacted appends a message to tr as rd redacts it, with no kept
// results.
func writeRedacted(t *testing.T, rd *redactor, tr *session.Transcript) func(agent.Message) {
	return func(m agent.Message) {
		if err := tr.Append(rd.Entry(session.MessageEntry(m), m, nil)); err != nil {
			t.Fatal(err)
		}
	}
}

// A redactor keeps its own copy of each secret, trimmed: it still scrubs after
// the owner wiped the value it was given, takes no secret twice, and leaves
// short words, which would blot out other text.
func TestRedactorKeepsCopiesOfItsSecrets(t *testing.T) {
	rec := newRedactor()
	owned := secret.NewValue("Password", "  hunter22  ")
	rec.addSecret(owned)
	rec.addSecret(secret.NewValue("Password", "hunter22"))
	rec.addSecret(secret.NewValue("Code", "ab"))
	owned.Wipe()
	if len(rec.secrets) != 1 {
		t.Fatalf("%d secrets kept", len(rec.secrets))
	}
	if got := rec.scrub("it is hunter22 or ab"); got != "it is "+"🔒Password"+" or ab" {
		t.Errorf("scrubbed to %q", got)
	}
	if got := fmt.Sprintf("%v %s %+v", rec.secrets, rec.secrets, rec); strings.Contains(got, "hunter22") {
		t.Errorf("formatting a redactor shows a secret: %q", got)
	}
}

// contentOf is the content of a turn of calls.
func contentOf(calls []ai.ToolCall) []ai.Content {
	var out []ai.Content
	for _, c := range calls {
		out = append(out, c)
	}
	return out
}

// The file keeps a turn's reasoning and signatures only as the model wrote
// them: a block of reasoning that holds a secret is left out, signature and
// all, and a turn with anything masked keeps no reasoning or signatures.
func TestRedactorMasksPerBlock(t *testing.T) {
	const word = "hunter22"
	rd := newRedactor()
	rd.addSecret(secret.NewValue("Password", word))
	signed := ai.ThinkingContent{Thinking: "Type it.", ThinkingSignature: "sig"}
	text := ai.TextContent{Text: "Typing.", TextSignature: `{"v":1,"id":"msg_1"}`}
	tap := ai.ToolCall{ID: "c1", Name: "phone_tap", Arguments: map[string]any{"ref": 3.0}, ThoughtSignature: `{"g":1}`}
	typed := ai.ToolCall{ID: "c2", Name: "phone_type", Arguments: map[string]any{"ref": 7.0, "text": "a new one"}}
	keep := func(blocks ...ai.Content) ai.Contents {
		return rd.Entry(session.MessageEntry(agent.Message{ID: "a", Kind: agent.KindAssistant,
			Message: ai.AssistantMessage{Content: blocks}}), agent.Message{Kind: agent.KindAssistant,
			Message: ai.AssistantMessage{Content: blocks}}, nil).Content
	}
	if got := keep(signed, text, tap); !reflect.DeepEqual(got, ai.Contents{signed, text, tap}) {
		t.Errorf("a turn with no secret: %#v", got)
	}
	bare := ai.Contents{ai.TextContent{Text: "Typing."}, ai.ToolCall{ID: "c1", Name: "phone_tap", Arguments: map[string]any{"ref": 3.0}}}
	for name, blocks := range map[string][]ai.Content{
		"secret in the reasoning": {ai.ThinkingContent{Thinking: "It is " + word, ThinkingSignature: "sig"}, signed, text, tap},
		"secret in a signature":   {ai.ThinkingContent{Thinking: "Look.", ThinkingSignature: `{"summary":"` + word + `"}`}, signed, text, tap},
		"secret in the text":      {signed, ai.TextContent{Text: "Typing " + word, TextSignature: text.TextSignature}, tap},
	} {
		got := keep(blocks...)
		want := bare
		if name == "secret in the text" {
			want = ai.Contents{ai.TextContent{Text: "Typing " + "🔒Password"}, bare[1]}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%#v\nwant\n%#v", name, got, want)
		}
	}
	got := keep(signed, text, typed)
	if len(got) != 2 || got[0] != (ai.TextContent{Text: "Typing."}) || got[1].(ai.ToolCall).Arguments["text"] != gateway.SecretMask {
		t.Errorf("a typed secret: %#v", got)
	}
}
