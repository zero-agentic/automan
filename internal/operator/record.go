package operator

import (
	"encoding/json"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/secret"
)

// operatorName is the transcript header's agent: Automan's own.
const operatorName = "operator"

// meta is Automan's part of a transcript's header (session.Header.Meta).
type meta struct {
	Device   string   `json:"device"`
	NoMemory bool     `json:"no_memory"`
	Apps     []string `json:"apps"`
	ReadOnly bool     `json:"read_only"`
	// Screen says the task is about the screen the phone showed as it
	// started (the task's own screen, not a background display).
	Screen    bool          `json:"screen,omitempty"`
	Scheduled scheduledMeta `json:"scheduled"`
	// Skills are the names of the person's skills the task had.
	Skills []string `json:"skills,omitempty"`
	// Job and Row are, for a row of a batch job, the job's id and the row's
	// number from 1: a restart does not offer it as the person's task.
	Job string `json:"job,omitempty"`
	Row int    `json:"row,omitempty"`
}

// scheduledMeta is what a scheduled task needs to be set up again.
type scheduledMeta struct {
	// On says the task was scheduled at all (a schedule's, run now or on
	// time), which the system prompt tells the model.
	On         bool   `json:"on,omitempty"`
	Unattended bool   `json:"unattended"`
	Condition  string `json:"condition"`
}

// raw is m as a header keeps it.
func (m meta) raw() json.RawMessage {
	if m.Apps == nil {
		m.Apps = []string{}
	}
	b, _ := json.Marshal(m)
	return b
}

// metaOf is Automan's part of h; zero when it has none.
func metaOf(h session.Header) meta {
	var m meta
	json.Unmarshal(h.Meta, &m)
	return m
}

// A task of Automan's own agent keeps a transcript (harness/session),
// so that it can be continued after Automan closed or crashed. It holds
// what the model read and wrote, the screen text included, which the history
// does not keep in full: the result of each call is the one Automan's own MCP
// session gave for it (mcp.KeptMeta), which has no text typed into a
// password or code field and no notification; the text such a call typed is
// in no entry, whoever writes it again (record.secrets), and a call whose
// result has no kept form is taken for a secret one if it typed; and no
// picture of the phone is, only the pictures the person shared. What the person wrote
// themselves, the task's words and their messages, stays as they wrote it,
// as it does in the history's title for the task.

// record is the transcript of one conversation, across its stretches.
type record struct {
	// id and path are the transcript's id and file.
	id, path string
	// secrets are the texts the task's calls typed into password and code
	// fields, which no later entry may hold. They are not kept: a task
	// that Automan restarted begins with none, and what was written
	// before holds only the mask.
	secrets []secret.Value
}

// addSecret keeps a copy of v, trimmed, unless it is too short to tell from
// other words or is kept already. The copy outlives v, which its owner wipes.
func (rec *record) addSecret(v secret.Value) {
	v.Open(func(plain string) error {
		text := strings.TrimSpace(plain)
		if len([]rune(text)) < 3 {
			return nil
		}
		kept := false
		for _, have := range rec.secrets {
			have.Open(func(p string) error { kept = kept || p == text; return nil })
		}
		if kept {
			return nil
		}
		rec.secrets = append(rec.secrets, secret.NewValue(v.Label(), text))
		return nil
	})
}

// scrub takes the secrets out of s.
func (rec *record) scrub(s string) string {
	return secret.NewMasker(rec.secrets).Replace(s)
}

// scrubAny takes the secrets out of every string of v, a decoded JSON
// value, which it returns (maps and slices are changed in place).
func (rec *record) scrubAny(v any) (out any) {
	secret.NewMasker(rec.secrets).Batch(func(replace func(string) string) {
		out = scrubValue(v, replace)
	})
	return out
}

func scrubValue(v any, replace func(string) string) any {
	switch v := v.(type) {
	case string:
		return replace(v)
	case map[string]any:
		for k, x := range v {
			v[k] = scrubValue(x, replace)
		}
		return v
	case []any:
		for i, x := range v {
			v[i] = scrubValue(x, replace)
		}
		return v
	}
	return v
}

// holds reports whether a JSON value, decoded, holds a secret in any of its
// strings or keys. A value that is not JSON holds one if it has any at all:
// it cannot be told.
func (rec *record) holds(raw json.RawMessage) bool {
	if len(raw) == 0 || len(rec.secrets) == 0 {
		return false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return true
	}
	found := false
	secret.NewMasker(rec.secrets).Batch(func(replace func(string) string) {
		var walk func(any) bool
		walk = func(v any) bool {
			switch v := v.(type) {
			case string:
				return replace(v) != v
			case map[string]any:
				for k, x := range v {
					if replace(k) != k || walk(x) {
						return true
					}
				}
			case []any:
				return slices.ContainsFunc(v, walk)
			}
			return false
		}
		found = walk(v)
	})
	return found
}

// clone copies a decoded JSON value.
func clone(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = clone(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = clone(x)
		}
		return out
	}
	return v
}

// createRecord starts the transcript of a task that has connected to its
// phone, as the gateway's task taskID, or that ended before it did, with
// the messages the person sent before it. It keeps none, and says so in the
// log, when the folder fails.
func (ru *run) createRecord(taskID, sid string, memory bool, sch *Scheduled) {
	dir := ru.r.opt.TranscriptDir
	if dir == "" {
		return
	}
	ru.mu.Lock()
	cfg, switches := ru.st.Config, ru.switches
	h := session.Header{
		ID: ru.st.ID, Agent: cfg.agentName(), Ref: taskID, Words: ru.st.Task, Created: ru.st.Started,
		Model:   modelOf(cfg),
		Limits:  session.Limits{Steps: cfg.MaxSteps, TimeMS: cfg.MaxTime.Milliseconds(), Cost: cfg.MaxCost},
		Session: sid, By: ru.req.Agent.Name,
	}
	m := meta{Device: ru.st.Device, NoMemory: !memory, Apps: ru.req.Apps, ReadOnly: ru.req.ReadOnly, Screen: ru.req.Extra.Screen}
	if j := ru.req.job; j != nil {
		// Attempts of a row share its task's id: each has a transcript of
		// its own.
		h.ID, m.Job, m.Row = "", j.id, j.row
	}
	for _, sk := range ru.skills.List() {
		m.Skills = append(m.Skills, sk.Name)
	}
	ru.mu.Unlock()
	if sch != nil {
		m.Scheduled = scheduledMeta{On: true, Unattended: sch.Unattended, Condition: sch.Condition}
	}
	h.Meta = m.raw()
	tr, err := session.Create(dir, h)
	if err != nil {
		log.Printf("harness: no transcript for the task on %s: %v", m.Device, err)
		return
	}
	ru.r.index.put(briefOf(session.Brief{Header: tr.Header(), Path: tr.Path(), Last: tr.Header().Created}))
	ru.mu.Lock()
	ru.tr, ru.rec = tr, &record{id: tr.Header().ID, path: tr.Path()}
	if ru.switches != switches {
		// The person chose another model while the file was created.
		e := session.ModelEntry(modelOf(ru.st.Config))
		e.At = time.Now()
		ru.writeLocked(e)
	}
	for _, m := range ru.early {
		ru.writeLocked(session.QueuedEntry(m))
	}
	ru.mu.Unlock()
}

// reopenRecord opens the transcript of a conversation that goes on
// (Continue) to append to it, and writes who continued it: by itself, the
// file read whole, while Continue holds the conversation (claimed). A
// transcript that cannot be opened is kept no more.
func (ru *run) reopenRecord(by string) {
	ru.mu.Lock()
	rec := ru.rec
	ru.mu.Unlock()
	if rec == nil {
		return
	}
	tr, err := session.Open(rec.path)
	if err == nil {
		if err = tr.Append(session.StretchEntry(by)); err != nil {
			tr.Close()
		}
	}
	ru.mu.Lock()
	defer ru.mu.Unlock()
	if err != nil {
		log.Printf("harness: transcript %s: %v", filepath.Base(rec.path), err)
		ru.rec = nil
		return
	}
	ru.tr = tr
	ru.r.index.continued(rec.id)
}

// finishRecord writes the end of a stretch, when it ended the task, and
// closes the transcript. Closing Automan ends the stretch with no end of
// its own: the person did not stop the task, and the next start shows it as
// interrupted. A conversation that ended before it reached the phone gets
// its transcript now, with no task, so that the phone's conversations still
// list it (Runner.Unreached).
func (ru *run) finishRecord(end runtime.End, summary string) {
	ru.mu.Lock()
	unreached := ru.rec == nil && ru.st.TaskID == "" && ru.req.job == nil && len(ru.st.Stretches) == 1
	memory, sch := !ru.st.Config.NoMemory && ru.r.opt.Memories != nil, ru.st.Scheduled
	ru.mu.Unlock()
	if unreached {
		ru.createRecord("", "", memory, sch)
	}
	ru.mu.Lock()
	tr, rec, stopped, met := ru.tr, ru.rec, ru.stopped, ru.st.Met
	ru.tr = nil
	ru.mu.Unlock()
	if tr == nil {
		return
	}
	defer tr.Close()
	if end == runtime.Stopped && !stopped && ru.r.ctx.Err() != nil {
		return
	}
	summary = rec.scrub(summary)
	if err := tr.Append(session.EndEntry(string(end), summary, met)); err != nil {
		log.Printf("harness: transcript %s: %v", filepath.Base(rec.path), err)
		return
	}
	tr.Sync()
	ru.r.index.ended(rec.id, end, summary, met)
}

// recorder writes the events of a stretch's agent to the transcript. It
// holds the model's turn back until its calls have their results (a call
// is secret only by its result), then writes the turn and its results, so
// that an entry is on disk before the next request.
type recorder struct {
	rec *record
	tr  *session.Transcript
	// shown and kept are the phone's screen the stretch's first message
	// carries, as the model read it and as the transcript keeps it.
	shown, kept string

	held    *agent.Message
	ended   bool
	results []agent.Message
	seen    map[string]seenResult
	broken  bool
}

// seenResult is what a call came to, from its ToolEnd.
type seenResult struct {
	text string
	res  phoneResult
}

func newRecorder(rec *record, tr *session.Transcript, shown, kept string) *recorder {
	return &recorder{rec: rec, tr: tr, shown: strings.TrimSpace(shown), kept: strings.TrimSpace(kept), seen: map[string]seenResult{}}
}

// on is the agent's subscriber.
func (c *recorder) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageAdded:
		c.message(e.Message)
	case agent.Cleared:
		c.force()
		c.append(session.ClearEntry(e.IDs))
	case agent.TurnStart:
		c.force()
		c.append(session.SendEntry(e.ID, e.Parts))
		c.sync()
	case agent.State:
		c.append(session.StateEntry(e.NoImages, e.Dropped))
	case agent.TurnEnd:
		c.ended = true
		c.maybe()
	case agent.ToolEnd:
		res, _ := e.Result.Details.(phoneResult)
		c.seen[e.Call.ID] = seenResult{text: e.Result.Text, res: res}
	case agent.RunEnd:
		c.force()
		c.sync()
	}
}

func (c *recorder) message(m agent.Message) {
	switch m.Kind {
	case agent.KindAssistant:
		c.force()
		c.held, c.ended, c.results = &m, false, nil
	case agent.KindToolResult:
		if c.held == nil {
			c.append(c.resultEntry(m))
			return
		}
		c.results = append(c.results, m)
		c.maybe()
	default:
		c.force()
		c.append(c.personEntry(m))
	}
}

// maybe writes the held turn once the request ended and every call has its
// result.
func (c *recorder) maybe() {
	if c.held != nil && c.ended && len(c.results) >= len(c.held.Message.(ai.AssistantMessage).ToolCalls()) {
		c.force()
	}
}

// force writes the held turn, with the results it has.
func (c *recorder) force() {
	if c.held == nil {
		return
	}
	m := *c.held
	e := session.MessageEntry(m)
	am, _ := m.Message.(ai.AssistantMessage)
	var changed bool
	e.Content, changed = c.content(am.Content)
	if len(e.Raw) == 0 || changed || c.rec.holds(am.Raw) {
		e.Raw = nil
	}
	results := c.results
	c.held, c.results = nil, nil
	c.append(e)
	for _, r := range results {
		c.append(c.resultEntry(r))
	}
}

// content is the model's turn as the transcript keeps it: the text a secret
// call typed is the mask (and the key it tapped on a passcode keypad is
// gone), and that text is a secret from then on, which no block holds, the
// text and the reasoning included; a fallback block that holds one is left
// out. changed says the turn's raw blocks go: a call or a text changed,
// whatever the length of the text.
func (c *recorder) content(blocks []ai.Content) (out ai.Contents, changed bool) {
	out = slices.Clone(blocks)
	for i, b := range out {
		if call, ok := b.(ai.ToolCall); ok {
			var hid bool
			call.Arguments, hid = c.hidden(call)
			changed = changed || hid
			out[i] = call
		}
	}
	out = slices.DeleteFunc(out, func(b ai.Content) bool {
		o, ok := b.(ai.OpaqueContent)
		return ok && c.rec.holds(o.JSON)
	})
	changed = changed || len(out) < len(blocks)
	for i, b := range out {
		switch b := b.(type) {
		case ai.TextContent:
			text := c.rec.scrub(b.Text)
			changed = changed || text != b.Text
			b.Text = text
			out[i] = b
		case ai.ThinkingContent:
			thinking, sig := c.rec.scrub(b.Thinking), c.rec.scrub(b.ThinkingSignature)
			changed = changed || thinking != b.Thinking || sig != b.ThinkingSignature
			b.Thinking, b.ThinkingSignature = thinking, sig
			out[i] = b
		case ai.ToolCall:
			b.Arguments = c.rec.scrubAny(b.Arguments).(map[string]any)
			out[i] = b
		}
	}
	return out, changed
}

// hidden are the arguments of a call with what a secret call typed masked,
// and whether that changed them.
func (c *recorder) hidden(call ai.ToolCall) (map[string]any, bool) {
	args := clone(call.Arguments).(map[string]any)
	if args == nil {
		args = map[string]any{}
	}
	// A call whose result has no kept form (the call failed, or Stop cut it
	// off) is judged by what it asked for: any type may have typed a
	// secret.
	k := c.seen[call.ID].res.kept
	if k == nil {
		k = &mcp.KeptMeta{}
		switch call.Name {
		case "phone_type":
			k.Secret = true
		case "phone_batch":
			steps, _ := args["steps"].([]any)
			k.SecretSteps = mcp.MaybeSecretSteps(steps)
		}
	}
	changed := false
	if call.Name == "phone_batch" {
		steps, _ := args["steps"].([]any)
		for _, j := range k.SecretSteps {
			if j >= 0 && j < len(steps) {
				step, _ := steps[j].(map[string]any)
				tool, _ := step["tool"].(string)
				changed = c.hide(step, tool) || changed
			}
		}
	} else if k.Secret {
		changed = c.hide(args, call.Name)
	}
	return args, changed
}

// hide masks what a secret step, of the tool (phone_tap or tap, ...), types,
// and drops which key of a passcode keypad it taps, as the gateway does for
// the history (gateway.hideSecret). It reports whether it changed anything.
func (c *recorder) hide(args map[string]any, tool string) bool {
	changed := false
	if text, _ := args["text"].(string); text != "" {
		c.rec.addSecret(secret.NewValue("", text))
		args["text"] = gateway.SecretMask
		changed = true
	}
	if strings.TrimPrefix(tool, "phone_") == "tap" {
		for _, k := range []string{"ref", "x", "y"} {
			if _, ok := args[k]; ok {
				delete(args, k)
				changed = true
			}
		}
	}
	return changed
}

// resultEntry is a tool result as the transcript keeps it: the result the
// MCP session says to keep, when the model read that very result.
func (c *recorder) resultEntry(m agent.Message) session.Entry {
	e := session.MessageEntry(m)
	text := m.Text()
	if s, ok := c.seen[m.Message.(ai.ToolResultMessage).ToolCallID]; ok && s.text == m.Text() && s.res.kept != nil {
		text = s.res.kept.Kept
	}
	e.Text = c.rec.scrub(text)
	return e
}

// personEntry is the entry of a message that is not the model's or a tool's:
// the person's words stay as they wrote them, the first screen is as the
// transcript keeps it, and Automan's own text holds no secret.
func (c *recorder) personEntry(m agent.Message) session.Entry {
	e := session.MessageEntry(m)
	switch m.Kind {
	case kindTask, kindResume:
		if c.shown != "" && c.kept != c.shown {
			e.Text = strings.ReplaceAll(e.Text, c.shown, c.kept)
		}
		if m.Kind == kindResume {
			e.Text = c.rec.scrub(e.Text)
		}
	case agent.KindSaid:
	default:
		e.Text = c.rec.scrub(e.Text)
	}
	return e
}

func (c *recorder) append(e session.Entry) {
	if c.broken {
		return
	}
	if err := c.tr.Append(e); err != nil {
		c.broken = true
		log.Printf("harness: transcript %s: %v", filepath.Base(c.rec.path), err)
	}
}

func (c *recorder) sync() {
	if !c.broken {
		c.tr.Sync()
	}
}
