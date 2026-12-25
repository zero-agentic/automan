package webconsole

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// The box under the assistant's thread, as the app has it on All phones:
// the models to pick, Ask Automan's model and reasoning, the skills, the
// agents and the permission modes a new conversation starts with, and
// what changes a conversation's own from its next request.

// boxModel is the model the box shows, Ask Automan's or a conversation's:
// its name, whether it reasons, the level it thinks at and the levels it
// has, and its context window (0 unknown).
type boxModel struct {
	Provider     string             `json:"provider"`
	ProviderName string             `json:"providerName,omitempty"`
	Model        string             `json:"model"`
	Name         string             `json:"name"`
	Reasoning    bool               `json:"reasoning,omitempty"`
	Thinking     ai.ThinkingLevel   `json:"thinking,omitempty"`
	Levels       []ai.ThinkingLevel `json:"levels"`
	Window       int                `json:"window,omitempty"`
}

// boxModelOf is the model of cfg, nil when it has none.
func (s *Server) boxModelOf(l models.List, cfg operator.Config) *boxModel {
	if cfg.NoModel() {
		return nil
	}
	info := l.Describe(cfg.LLM())
	b := &boxModel{Provider: cfg.Provider, Model: cfg.Model, Name: cfg.Model, Reasoning: info.Reasoning, Levels: operator.ThinkingChoices(info),
		Window: info.ContextWindow}
	if p, ok := l.Find(cfg.Provider); ok {
		b.ProviderName = s.opt.ProviderName(p)
		if m, ok := p.Model(cfg.Model); ok {
			b.Name = m.Label()
		}
	}
	if info.Reasoning {
		b.Thinking = operator.ThinkingOf(info, cfg.Thinking)
	}
	return b
}

// pickProvider is a provider of the model menu, with its models that may
// be picked.
type pickProvider struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Models []pickModel `json:"models"`
}

// pickModel is a model of the menu: its name, and its ID when it has a
// name of its own; whether it reads pictures and reasons, its context
// window, and what it costs a million tokens, nil when unknown.
type pickModel struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Named     bool               `json:"named,omitempty"`
	Pictures  bool               `json:"pictures,omitempty"`
	Reasoning bool               `json:"reasoning,omitempty"`
	Window    int                `json:"window,omitempty"`
	Price     *ai.ModelCostRates `json:"price"`
}

// pickable are the providers whose models may be picked, with only those
// models: on, and with the key they need.
func (s *Server) pickable(l models.List) []models.Provider {
	var out []models.Provider
	for _, p := range l.Enabled() {
		if p.KeyOptional() || s.opt.HasKey(p.KeyName()) {
			out = append(out, p)
		}
	}
	return out
}

// pickableModel is the model of a provider that may be picked.
func (s *Server) pickableModel(provider, model string) (models.Provider, models.Model, bool) {
	for _, p := range s.pickable(s.opt.Models()) {
		if m, ok := p.Model(model); ok && p.ID == provider {
			return p, m, true
		}
	}
	return models.Provider{}, models.Model{}, false
}

// boxAgent is an agent a new conversation may run, and whether it takes
// the files and pasted text a message attaches.
type boxAgent struct {
	Name  string `json:"name"`
	Files bool   `json:"files,omitempty"`
}

type boxSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// boxGuide is a guide that comes with Automan, which every conversation
// may use: its app, the app's package names and bundle IDs, and its names
// on phones.
type boxGuide struct {
	ID      string   `json:"id"`
	App     string   `json:"app"`
	Android []string `json:"android,omitempty"`
	IOS     []string `json:"ios,omitempty"`
	Names   []string `json:"names,omitempty"`
}

// boxLimits are what a message carries at most.
type boxLimits struct {
	Images     int `json:"images"`
	ImageBytes int `json:"imageBytes"`
	Files      int `json:"files"`
	FileBytes  int `json:"fileBytes"`
	Pasted     int `json:"pasted"`
}

// composer is what the box offers: Ask Automan's model (nil while none is
// chosen) and the models to pick; the person's skills that are on (nil
// when the runner keeps none) and the guides; the agents without a phone,
// the first a new conversation's unless another is chosen; the mode
// Automan's tasks follow, and its agent's name when it is the agent's
// own; the person's ask rules; and the limits.
type composer struct {
	Ask       *boxModel      `json:"ask"`
	Providers []pickProvider `json:"providers"`
	Skills    []boxSkill     `json:"skills"`
	Guides    []boxGuide     `json:"guides"`
	Agents    []boxAgent     `json:"agents"`
	Mode      policy.Mode    `json:"mode"`
	ModeAgent string         `json:"modeAgent,omitempty"`
	AskRules  int            `json:"askRules"`
	Limits    boxLimits      `json:"limits"`
}

func (s *Server) serveComposer(w http.ResponseWriter, r *http.Request) {
	l := s.opt.Models()
	out := composer{Providers: []pickProvider{}, Guides: []boxGuide{}, Agents: []boxAgent{},
		Limits: boxLimits{operator.MaxImages, operator.MaxImageBytes, operator.MaxFiles, operator.MaxFileBytes, operator.MaxPastedChars}}
	if cfg, ok := s.opt.Config(); ok {
		out.Ask = s.boxModelOf(l, cfg)
	}
	for _, p := range s.pickable(l) {
		g := pickProvider{ID: p.ID, Name: s.opt.ProviderName(p), Models: []pickModel{}}
		for _, m := range p.Models {
			info := models.List{p}.Describe(p.LLM(m))
			pm := pickModel{ID: m.ID, Name: m.Label(), Named: m.Name != "", Pictures: slices.Contains(info.Input, ai.InputImage),
				Reasoning: info.Reasoning, Window: info.ContextWindow}
			if r, ok := models.Rates(info, time.Now()); ok {
				pm.Price = &r
			}
			g.Models = append(g.Models, pm)
		}
		out.Providers = append(out.Providers, g)
	}
	if st := s.opt.Assistant.Skills(); st != nil {
		out.Skills = []boxSkill{}
		list, _ := st.List()
		for _, sk := range list {
			if sk.On {
				out.Skills = append(out.Skills, boxSkill{sk.Name, sk.Description})
			}
		}
	}
	for _, g := range guides.All() {
		out.Guides = append(out.Guides, boxGuide{g.ID, g.App, g.Android, g.IOS, g.Names})
	}
	defs := s.definitions()
	for _, name := range operator.AssistantAgents(defs) {
		out.Agents = append(out.Agents, boxAgent{name, s.takesFiles(defs, name)})
	}
	var own bool
	if out.Mode, own = s.opt.Mode(); own {
		out.ModeAgent = gateway.BuiltinAgent
	}
	for _, rule := range s.opt.Fleet.Rules().File {
		if rule.Decision == "ask" {
			out.AskRules++
		}
	}
	writeJSON(w, out)
}

// definitions are the runner's agents.
func (s *Server) definitions() []operator.Definition {
	d := s.opt.Assistant.Definitions()
	if d == nil {
		return nil
	}
	list, _ := d.List()
	return list
}

// takesFiles reports whether a conversation of the agent named takes the
// files and pasted text a message attaches.
func (s *Server) takesFiles(defs []operator.Definition, agent string) bool {
	i := slices.IndexFunc(defs, func(d operator.Definition) bool { return d.Name == agent })
	return i >= 0 && s.opt.Assistant.TakesFiles(defs[i])
}

// chatBox is a conversation as its box goes on with it: its model, the
// person's skills it may use, its permission mode and whether the person
// chose it, whether it only looks (no mode to choose), how much of the
// window it fills, and whether it takes files.
type chatBox struct {
	Model    *boxModel   `json:"model"`
	Skills   []string    `json:"skills"`
	Mode     policy.Mode `json:"mode"`
	ModeSet  bool        `json:"modeSet,omitempty"`
	ReadOnly bool        `json:"readOnly,omitempty"`
	Context  boxContext  `json:"context"`
	Files    bool        `json:"files,omitempty"`
}

// boxContext is runtime.Context, as the box's meter reads it.
type boxContext struct {
	Tokens    int64 `json:"tokens"`
	Window    int64 `json:"window,omitempty"`
	Estimated bool  `json:"estimated,omitempty"`
}

func (s *Server) chatBoxOf(st operator.Status) *chatBox {
	b := &chatBox{Model: s.boxModelOf(s.opt.Models(), st.Config), Skills: st.Skills, Mode: st.Mode, ModeSet: st.ModeSet, ReadOnly: st.ReadOnly,
		Context: boxContext{st.Context.Tokens, st.Context.Window, st.Context.Estimated}, Files: s.takesFiles(s.definitions(), st.Config.AgentName())}
	if b.Skills == nil {
		b.Skills = []string{}
	}
	return b
}

// pick is a model of a provider the box picks.
type pick struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// level is a thinking level the box picks.
type level struct {
	Level ai.ThinkingLevel `json:"level"`
}

var errNotPickable = errors.New("the model is off or its provider has no key")

// setAskModel makes a model Ask Automan's: a new conversation's.
func (s *Server) setAskModel(w http.ResponseWriter, r *http.Request) {
	var body pick
	if !readJSON(w, r, &body) || !s.settable(w) {
		return
	}
	p, m, ok := s.pickableModel(body.Provider, body.Model)
	if !ok {
		answer(w, errNotPickable)
		return
	}
	answer(w, s.opt.SetAsk(r.Context(), models.Ref{Provider: p.ID, Model: m.ID}.String(), ""))
}

// setAskThinking makes a level Ask Automan's, one its model has.
func (s *Server) setAskThinking(w http.ResponseWriter, r *http.Request) {
	var body level
	if !readJSON(w, r, &body) || !s.settable(w) {
		return
	}
	cfg, ok := s.opt.Config()
	if !ok {
		answer(w, errNoModel)
		return
	}
	if !slices.Contains(operator.ThinkingChoices(s.opt.Models().Describe(cfg.LLM())), body.Level) {
		writeError(w, http.StatusBadRequest, "level")
		return
	}
	answer(w, s.opt.SetAsk(r.Context(), "", body.Level))
}

// settable reports whether Ask Automan's settings can change here, which
// only the app's can.
func (s *Server) settable(w http.ResponseWriter) bool {
	if s.opt.SetAsk == nil {
		writeError(w, http.StatusNotFound, "no_settings")
		return false
	}
	return true
}

// held is the conversation id the runner holds, for a change to it; one
// on disk opens, and the person tries again.
func (s *Server) held(w http.ResponseWriter, id string) (operator.Status, bool) {
	if !s.known(w, id) {
		return operator.Status{}, false
	}
	st, ok := s.opt.Assistant.Conversation(id)
	if !ok {
		if s.open(w, id) {
			answer(w, errChatLoading)
		}
	}
	return st, ok
}

func (s *Server) setChatModel(w http.ResponseWriter, r *http.Request) {
	var body pick
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if _, ok := s.held(w, id); !ok {
		return
	}
	p, m, ok := s.pickableModel(body.Provider, body.Model)
	if !ok {
		answer(w, errNotPickable)
		return
	}
	answer(w, s.opt.Assistant.SetModel(id, p.LLM(m)))
}

func (s *Server) setChatThinking(w http.ResponseWriter, r *http.Request) {
	var body level
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	st, ok := s.held(w, id)
	if !ok {
		return
	}
	if !slices.Contains(operator.ThinkingChoices(s.opt.Models().Describe(st.Config.LLM())), body.Level) {
		writeError(w, http.StatusBadRequest, "level")
		return
	}
	answer(w, s.opt.Assistant.SetThinking(id, body.Level))
}

func (s *Server) setChatSkills(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Skills []string `json:"skills"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if _, ok := s.held(w, id); !ok {
		return
	}
	if body.Skills == nil {
		body.Skills = []string{}
	}
	answer(w, s.opt.Assistant.SetSkills(id, body.Skills))
}

// setChatMode makes a mode the conversation's, "" to follow again.
func (s *Server) setChatMode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode policy.Mode `json:"mode"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Mode != "" && !body.Mode.Valid() {
		writeError(w, http.StatusBadRequest, "mode")
		return
	}
	id := r.PathValue("id")
	if _, ok := s.held(w, id); !ok {
		return
	}
	answer(w, s.opt.Assistant.SetMode(id, body.Mode))
}

// extraOf is what goes with a message m to a conversation that takes
// files or not, and its words: words longer than a message's become
// pasted text where it takes files, and a message of only pictures or
// files asks about them, as the box in the app sends them.
func (s *Server) extraOf(m message, files bool) (string, operator.Extra, error) {
	x := operator.Extra{Phones: m.Phones}
	for _, id := range m.Images {
		u, ok := s.uploads.get(id, upPicture)
		if !ok {
			return "", x, errUploadGone
		}
		data, err := u.read()
		if err != nil {
			return "", x, err
		}
		x.Images = append(x.Images, operator.Image{Data: data, MIME: u.mime})
	}
	for _, id := range m.Files {
		u, ok := s.uploads.get(id, upFile)
		if !ok {
			return "", x, errUploadGone
		}
		x.Files = append(x.Files, u.path)
	}
	for _, id := range m.Pasted {
		u, ok := s.uploads.get(id, upPasted)
		if !ok {
			return "", x, errUploadGone
		}
		data, err := u.read()
		if err != nil {
			return "", x, err
		}
		x.Pasted = append(x.Pasted, string(data))
	}
	text := m.Text
	if files && utf8.RuneCountInString(text) > operator.MaxPastedChars {
		x.Pasted, text = append(x.Pasted, text), ""
	}
	if strings.TrimSpace(text) == "" {
		switch {
		case len(x.Images) > 0:
			text = locales.ComposerPicturesDefault()
		case len(x.Files)+len(x.Pasted) > 0:
			text = locales.ComposerFilesDefault()
		}
	}
	return text, x, nil
}
