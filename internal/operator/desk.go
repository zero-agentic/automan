package operator

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
)

// The desk is Ask Automan without a phone: a conversation that works with
// the person's files, datasets and tasks on their phones (agents/desk.md).
// A conversation whose definition has no phone has no device and no
// gateway task. Without finish, a turn of text ends the Run, as in pi: the
// text is its reply, and the stretch ends Done.

// deskName is the desk's built-in definition.
const deskName = "desk"

// deskNotesPrompt is what the desk's system prompt says of notes, when it
// suggests them.
const deskNotesPrompt = "When the person tells you something about themselves or how they like things done that will matter again, suggest a note with remember. " +
	"The person decides. Suggest few, and only what is worth keeping."

// deskPrompt is the desk's part of its system prompt: the definition's
// body as the preamble, then its skills and notes; the runtime adds the
// tools, their guidelines and pi's rules.
func (ru *run) deskPrompt(def Definition, cfg Config, notes bool, skills string) extensions.BuildSystemPromptOptions {
	p := extensions.BuildSystemPromptOptions{Preamble: strings.ReplaceAll(def.Body, stepsMark, strconv.Itoa(cfg.MaxSteps))}
	p.Sections = append(p.Sections, extensions.Section{Name: "skills", Content: strings.TrimSpace(skills)})
	if notes {
		p.Sections = append(p.Sections, extensions.Section{Name: "notes", Content: deskNotesPrompt})
	}
	return p
}

// deskStepStatus is a desk's call's status in its log: done, or the code of
// its error, from its result's text.
func deskStepStatus(failed bool, text string) string {
	if !failed {
		return "done"
	}
	if code, ok := strings.CutPrefix(text, "error: "); ok {
		code, _, _ = strings.Cut(code, "\n")
		return code
	}
	return "error"
}

// deskCard is what a desk's call started, for the card the panel shows:
// task_run's conversation, job_propose's batch task.
type deskCard struct{ task, job string }

// deskCardOf reads it off the first line of the call's result.
func deskCardOf(tool, text string) deskCard {
	first, _, _ := strings.Cut(text, "\n")
	var c deskCard
	switch tool {
	case taskRunName:
		if id, ok := strings.CutPrefix(first, taskStartedText); ok {
			c.task, _, _ = strings.Cut(id, " ")
		}
	case jobProposeName:
		if id, ok := strings.CutPrefix(first, jobProposedText); ok {
			c.job, _, _ = strings.Cut(id, " ")
		}
	}
	return c
}

// deskStepIntent is what a desk's call is about, for its log: the file,
// dataset, phone, task or batch task it names.
func deskStepIntent(c ai.ToolCall) string {
	for _, k := range []string{"path", "dataset", "source", "phone", "task", "job", "pattern"} {
		if v, _ := c.Arguments[k].(string); v != "" {
			return cut(v, 120)
		}
	}
	return ""
}

// localEnd is how a stretch without a phone ends: as its finish said, or
// with a turn of text, which is its reply: the stretch is Done with it as
// its summary, whole.
func (s *stretch) localEnd(end runtime.End, summary string, ran *agent.End) (runtime.End, string) {
	if end == runtime.Stopped {
		return s.ru.stoppedEnd()
	}
	if f := s.finished; f != nil {
		return f.end, f.summary
	}
	if ran != nil && ran.Reason == agent.Idle {
		return runtime.Done, s.idle
	}
	return end, summary
}

// Desks returns the conversations without a phone, newest first: those the
// Runner holds as they are, the others as the index has them (Peek).
func (r *Runner) Desks() []Status {
	var out []Status
	seen := map[string]bool{}
	r.mu.Lock()
	for id, ru := range r.runs {
		if !ru.hasPhone() {
			out, seen[id] = append(out, ru.status()), true
		}
	}
	r.mu.Unlock()
	for _, b := range r.index.all() {
		if b.Device == "" && !seen[b.ID] {
			out = append(out, briefStatus(b))
		}
	}
	slices.SortFunc(out, func(a, b Status) int { return lastChange(b).Compare(lastChange(a)) })
	return out
}

// lastChange is when a conversation started, was continued or ended last.
func lastChange(s Status) time.Time {
	at := s.Started
	if s.Resumed.After(at) {
		at = s.Resumed
	}
	if s.Ended.After(at) {
		at = s.Ended
	}
	return at
}
