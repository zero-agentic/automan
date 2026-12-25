package webconsole

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// rulesFleet has the person's rules.
type rulesFleet struct {
	*fakeFleet
	rules gateway.RulesView
}

func (f *rulesFleet) Rules() gateway.RulesView { return f.rules }

// asked is what the box set of Ask Automan's.
type asked struct {
	model string
	level ai.ThinkingLevel
}

// composerServer is a console whose runner has the assistant and the
// person's writer, an agent without a phone that takes files; a skill on
// and one off; and Anthropic with its key, OpenAI without, Ollama, which
// needs none, and DeepSeek off. Ask Automan uses Claude Opus 5.5.
func composerServer(t *testing.T) (*Server, *fakeAssistant, *[]asked) {
	t.Helper()
	agents, kit := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(agents, "writer.md"), "---\nname: writer\ndescription: Writes.\nextensions: [files]\n---\nYou write.\n")
	write(filepath.Join(kit, "prices", "SKILL.md"), "---\nname: prices\ndescription: Collects prices.\n---\nCollect them.\n")
	write(filepath.Join(kit, "drafts", "SKILL.md"), "---\nname: drafts\ndescription: Writes drafts.\n---\nWrite them.\n")
	write(filepath.Join(kit, "off.json"), `["drafts"]`)
	a := &fakeAssistant{all: []operator.Status{
		{ID: "c1", Task: "Collect prices", Config: operator.Config{Provider: "anthropic", Model: "claude-sonnet-5-5", Thinking: ai.ThinkingHigh},
			Skills: []string{"prices"}, Mode: policy.ModeRules},
		{ID: "c2", Task: "On disk"},
	}, loaded: map[string]bool{"c1": true}, defs: operator.OpenDefinitions(agents), skills: operator.OpenSkills(kit), files: []string{"writer"}}
	l := models.List{
		{ID: "anthropic", On: true, Models: []models.Model{{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", On: true},
			{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", On: true}, {ID: "claude-haiku-4-5", On: false}}},
		{ID: "openai", On: true, Models: []models.Model{{ID: "gpt-5.5", On: true}}},
		{ID: "ollama", On: true, Models: []models.Model{{ID: "llama4", On: true}}},
		{ID: "deepseek", Models: []models.Model{{ID: "deepseek-v4-pro", On: true}}},
	}
	var sets []asked
	f := &rulesFleet{fakeFleet: newFakeFleet(), rules: gateway.RulesView{File: []gateway.RuleView{{Decision: "ask"}, {Decision: "deny"}, {Decision: "ask"}}}}
	s := testServerWith(t, Options{Fleet: f, Assistant: a,
		Config: func() (operator.Config, bool) {
			return operator.Config{Provider: "anthropic", Model: "claude-opus-5-5", Thinking: ai.ThinkingOff}.Normalize(), true
		},
		Mode:         func() (policy.Mode, bool) { return policy.ModeAuto, false },
		Models:       func() models.List { return l },
		HasKey:       func(name string) bool { return name == "anthropic" },
		ProviderName: func(p models.Provider) string { return strings.ToUpper(p.ID) },
		SetAsk: func(_ context.Context, model string, level ai.ThinkingLevel) error {
			sets = append(sets, asked{model, level})
			return nil
		},
	})
	t.Cleanup(s.uploads.clear)
	return s, a, &sets
}

// The box offers the models of the providers that are on and have their
// key, Ask Automan's model at the level it reasons at, the skills that are
// on, the agents without a phone, and the mode Automan's tasks follow.
func TestComposer(t *testing.T) {
	s, _, _ := composerServer(t)
	w := request(s, "GET", "/api/composer", "100.64.0.2", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("composer: %d %s", w.Code, w.Body)
	}
	var c composer
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range c.Providers {
		for _, m := range p.Models {
			got = append(got, p.Name+"/"+m.ID)
		}
	}
	if want := []string{"ANTHROPIC/claude-opus-5-5", "ANTHROPIC/claude-sonnet-5-5", "OLLAMA/llama4"}; !slices.Equal(got, want) {
		t.Errorf("models %v, want %v", got, want)
	}
	if opus := c.Providers[0].Models[0]; opus.Name != "Claude Opus 5.5" || !opus.Named || !opus.Reasoning || opus.Window == 0 || opus.Price == nil {
		t.Errorf("Opus 5.5 as %+v", opus)
	}
	if ll := c.Providers[1].Models[0]; ll.Named || ll.Price != nil {
		t.Errorf("a local model as %+v", ll)
	}
	// Opus 5.5 cannot stop thinking: Off is Low.
	if a := c.Ask; a == nil || a.Name != "Claude Opus 5.5" || a.ProviderName != "ANTHROPIC" || a.Thinking != ai.ThinkingLow || slices.Contains(a.Levels, ai.ThinkingOff) {
		t.Errorf("Ask Automan's model %+v", a)
	}
	if len(c.Skills) != 1 || c.Skills[0].Name != "prices" || len(c.Guides) == 0 {
		t.Errorf("skills %+v, %d guides", c.Skills, len(c.Guides))
	}
	if want := []boxAgent{{"assistant", false}, {"writer", true}}; !slices.Equal(c.Agents, want) {
		t.Errorf("agents %+v, want %+v", c.Agents, want)
	}
	if c.Mode != policy.ModeAuto || c.ModeAgent != "" || c.AskRules != 2 || c.Limits.Images != operator.MaxImages {
		t.Errorf("mode %q (agent's %q), %d ask rules, limits %+v", c.Mode, c.ModeAgent, c.AskRules, c.Limits)
	}
}

// pngOf is a picture of a pixel, PNG.
func pngOf(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// uploadTo sends body as an upload of kind under name.
func uploadTo(s *Server, kind, name string, body []byte) *httptest.ResponseRecorder {
	return send(s, "POST", uploadPath+"?kind="+kind+"&name="+name, "100.64.0.2", string(body),
		map[string]string{"Origin": "https://" + host + ":" + Port, "Content-Type": "application/octet-stream"})
}

func uploadID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct{ ID string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	return out.ID
}

// An upload is a picture of the types and size a task takes, a file of at
// most MaxFileBytes, or text, kept under the last part of its name.
func TestUploads(t *testing.T) {
	s, _, _ := composerServer(t)
	if w := uploadTo(s, "picture", "a.png", []byte("not a picture")); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "a.png") {
		t.Errorf("text as a picture: %d %s", w.Code, w.Body)
	}
	big := append(pngOf(t), make([]byte, operator.MaxImageBytes)...)
	if w := uploadTo(s, "picture", "big.png", big); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a picture past its limit: %d", w.Code)
	}
	if w := uploadTo(s, "file", "huge.bin", make([]byte, operator.MaxFileBytes+1)); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a file past its limit: %d", w.Code)
	}
	if w := uploadTo(s, "script", "a.sh", []byte("x")); w.Code != http.StatusBadRequest {
		t.Errorf("an upload of no kind: %d", w.Code)
	}
	if w := requestBody(s, "POST", uploadPath+"?kind=file&name=a.txt", "100.64.0.2", "{}"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("an upload as JSON: %d", w.Code)
	}
	if w := uploadTo(s, "pasted", "", []byte{0xff, 0xfe}); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("pasted text that is not UTF-8: %d", w.Code)
	}
	id := uploadID(t, uploadTo(s, "file", "..%2F..%2Fnotes.txt", []byte("notes")))
	u, ok := s.uploads.get(id, upFile)
	if !ok || filepath.Base(u.path) != "notes.txt" || !strings.HasPrefix(u.path, s.uploads.dir) {
		t.Errorf("kept at %q", u.path)
	}
	if _, ok := s.uploads.get(id, upPicture); ok {
		t.Error("a file used as a picture")
	}
}

// A new conversation starts with the agent, skills and mode chosen, and
// with the pictures and files uploaded for it, which then go; long words
// become pasted text where the agent takes files.
func TestStartWith(t *testing.T) {
	s, a, _ := composerServer(t)
	pic := uploadID(t, uploadTo(s, "picture", "shot.png", pngOf(t)))
	doc := uploadID(t, uploadTo(s, "file", "report.pdf", []byte("%PDF-1.7")))
	long := strings.Repeat("x", operator.MaxPastedChars+1)
	body, _ := json.Marshal(map[string]any{"text": long, "agent": "writer", "skills": []string{}, "mode": "full",
		"images": []string{pic}, "files": []string{doc}, "phones": []string{"a1"}})
	if w := requestBody(s, "POST", "/api/chats", "100.64.0.2", string(body)); w.Code != http.StatusOK {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	cfg, req := a.started[0], a.reqs[0]
	if cfg.Agent != "writer" || req.Skills == nil || len(req.Skills) != 0 || req.Mode != policy.ModeFull {
		t.Errorf("started %q with skills %#v in %q", cfg.Agent, req.Skills, req.Mode)
	}
	x := req.Extra
	if len(x.Images) != 1 || x.Images[0].MIME != "image/png" || len(x.Files) != 1 || filepath.Base(x.Files[0]) != "report.pdf" ||
		!slices.Equal(x.Pasted, []string{long}) || !slices.Equal(x.Phones, []string{"a1"}) || req.Task == "" {
		t.Errorf("task %.20q with %d pictures, files %v, %d pasted, phones %v", req.Task, len(x.Images), x.Files, len(x.Pasted), x.Phones)
	}
	if _, ok := s.uploads.get(pic, upPicture); ok {
		t.Error("a picture that went stays")
	}

	// The assistant takes no files; an agent of none is the first.
	if w := requestBody(s, "POST", "/api/chats", "100.64.0.2", `{"text":"`+long+`","agent":"nobody"}`); w.Code != http.StatusOK {
		t.Fatalf("start: %d", w.Code)
	}
	if cfg, req := a.started[1], a.reqs[1]; cfg.Agent != operator.AssistantAgent || req.Task != long || req.Skills != nil || req.Extra.Pasted != nil {
		t.Errorf("started %q with skills %#v, %d pasted", cfg.Agent, req.Skills, len(req.Extra.Pasted))
	}
	if w := requestBody(s, "POST", "/api/chats", "100.64.0.2", `{"text":"hi","images":["gone"]}`); w.Code != http.StatusConflict || len(a.started) != 2 {
		t.Errorf("a picture that is not there: %d", w.Code)
	}
	if w := requestBody(s, "POST", "/api/chats", "100.64.0.2", `{"text":"hi","mode":"yolo"}`); w.Code != http.StatusBadRequest {
		t.Errorf("a mode of none: %d", w.Code)
	}

	// A message of only a picture asks about it.
	pic = uploadID(t, uploadTo(s, "picture", "shot.png", pngOf(t)))
	if w := requestBody(s, "POST", "/api/chats/c1/messages", "100.64.0.2", `{"text":"","images":["`+pic+`"]}`); w.Code != http.StatusOK {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	if len(a.sent) != 1 || len(a.sent[0].Images) != 1 || strings.TrimSpace(a.texts[0]) == "" {
		t.Errorf("sent %q with %+v", a.texts, a.sent)
	}
}

// A conversation's box shows its own model, skills, mode and context, and
// changes them; Ask Automan's model and level change through the app.
func TestBoxChanges(t *testing.T) {
	s, a, sets := composerServer(t)
	owner := "100.64.0.2"
	w := request(s, "GET", "/api/chats/c1", owner, nil)
	var c chat
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || c.Box == nil {
		t.Fatalf("chat: %d %s", w.Code, w.Body)
	}
	if b := c.Box; b.Model == nil || b.Model.Name != "Claude Sonnet 5.5" || b.Model.Thinking != ai.ThinkingHigh || !slices.Equal(b.Skills, []string{"prices"}) ||
		b.Mode != policy.ModeRules || b.Files {
		t.Errorf("box %+v, model %+v", b, b.Model)
	}
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/api/chats/c1/model", `{"provider":"anthropic","model":"claude-opus-5-5"}`, http.StatusOK},
		{"/api/chats/c1/model", `{"provider":"openai","model":"gpt-5.5"}`, http.StatusConflict},
		{"/api/chats/c1/model", `{"provider":"anthropic","model":"claude-haiku-4-5"}`, http.StatusConflict},
		{"/api/chats/c1/thinking", `{"level":"off"}`, http.StatusOK},
		{"/api/chats/c1/thinking", `{"level":"loud"}`, http.StatusBadRequest},
		{"/api/chats/c1/skills", `{"skills":null}`, http.StatusOK},
		{"/api/chats/c1/mode", `{"mode":"read_only"}`, http.StatusOK},
		{"/api/chats/c1/mode", `{"mode":""}`, http.StatusOK},
		{"/api/chats/c1/mode", `{"mode":"yolo"}`, http.StatusBadRequest},
		{"/api/chats/c2/mode", `{"mode":"auto"}`, http.StatusConflict},
		{"/api/composer/model", `{"provider":"ollama","model":"llama4"}`, http.StatusOK},
		{"/api/composer/model", `{"provider":"deepseek","model":"deepseek-v4-pro"}`, http.StatusConflict},
		{"/api/composer/thinking", `{"level":"max"}`, http.StatusOK},
		{"/api/composer/thinking", `{"level":"off"}`, http.StatusBadRequest},
	} {
		if w := requestBody(s, "POST", tc.path, owner, tc.body); w.Code != tc.code {
			t.Errorf("%s %s: %d, want %d", tc.path, tc.body, w.Code, tc.code)
		}
	}
	if want := []string{"model anthropic/claude-opus-5-5", "thinking off", "skills []", "mode read_only", "mode "}; !slices.Equal(a.changed, want) {
		t.Errorf("changed %q, want %q", a.changed, want)
	}
	if want := []asked{{"ollama/llama4", ""}, {"", ai.ThinkingMax}}; !slices.Equal(*sets, want) {
		t.Errorf("Ask Automan's %+v, want %+v", *sets, want)
	}
	if !slices.Contains(a.opened, "c2") {
		t.Error("a change to a conversation on disk did not open it")
	}
}
