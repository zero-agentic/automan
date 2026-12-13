package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/policy"
)

// A conversation runs in a permission mode (policy.Mode): the one the
// person chose for it (Request.Mode, SetMode), else the one it follows,
// its agent's in Settings › Agents (Automan's, or that of the agent that
// handed it the task), else the default. In the stretches of an agent that
// handed it the task, and in the rest of a person's stretch once that agent
// spoke in it, the person's choice only narrows the agent's mode.
// The gateway asks the run for the chosen one before each action
// (gateway.AgentInfo.ModeOf). The file keeps the mode it began with in its
// header and each change as an app entry (modeRecord); the model hears the
// mode in a note of its own before a stretch's first request and after a
// change (modeNote).

// kindMode is Automan's note to the model of the conversation's mode.
const kindMode agent.Kind = "mode"

// ErrBadMode: the mode is none of policy.Modes.
var ErrBadMode = errors.New("harness: unknown permission mode")

// Kinds of the app entries of a conversation's file.
const (
	entrySkills = "skills"
	entryMode   = "mode"
)

// modeRecord is a change of the mode the person chose for a conversation,
// as its file keeps it ("" follows again), and the mode a note told the
// model of (agent.Message.Details).
type modeRecord struct {
	Kind string      `json:"kind"`
	Mode policy.Mode `json:"mode"`
}

func (r modeRecord) raw() json.RawMessage {
	r.Kind = entryMode
	data, _ := json.Marshal(r)
	return data
}

// lastMode is the mode a conversation read back from its file was chosen
// in: that of its last change, else the one its header names.
func lastMode(began policy.Mode, changes []json.RawMessage) policy.Mode {
	for i := len(changes) - 1; i >= 0; i-- {
		var rec modeRecord
		if json.Unmarshal(changes[i], &rec) == nil && rec.Kind == entryMode {
			return rec.Mode
		}
	}
	return began
}

// chosen is the mode the person chose for the conversation, "" when it
// follows. The gateway reads it before each action.
func (ru *run) chosen() policy.Mode {
	ru.modeMu.Lock()
	defer ru.modeMu.Unlock()
	return ru.mode
}

// sessionMode is the person's choice as the gateway reads it for a task an
// agent handed: none once that agent spoke in the person's stretch, unless
// it narrows the agent's mode.
func (ru *run) sessionMode() policy.Mode {
	ru.modeMu.Lock()
	m, heard := ru.mode, ru.heard
	ru.modeMu.Unlock()
	if heard && m != "" {
		if own, _ := ru.followed(); own.StricterThan(m) {
			return ""
		}
	}
	return m
}

// agentSpoke marks the person's stretch now running as one the agent that handed
// the task spoke in.
func (ru *run) agentSpoke() {
	ru.modeMu.Lock()
	ru.heard = true
	ru.modeMu.Unlock()
}

// followed is the mode the conversation follows while the person chose
// none, and where it comes from.
func (ru *run) followed() (policy.Mode, policy.ModeFrom) {
	if ru.r.opt.Server == nil {
		return policy.ModeAuto, policy.ModeFromDefault
	}
	return ru.r.opt.Server.ModeFollowed(ru.req.Agent.Name)
}

// modeNow is the mode the conversation's actions run in, and where it
// comes from: a read-only task's, the person's choice, or the one it
// follows. byAgent says the agent that handed it the task drives it, or
// spoke in the person's stretch: the person's choice then only narrows
// (gateway's modeOf).
func (ru *run) modeNow(byAgent bool) (policy.Mode, policy.ModeFrom) {
	ru.modeMu.Lock()
	chosen, heard := ru.mode, ru.heard
	ru.modeMu.Unlock()
	return ru.modeWith(chosen, byAgent || heard)
}

// modeWith is modeNow with chosen as the person's choice.
func (ru *run) modeWith(chosen policy.Mode, byAgent bool) (policy.Mode, policy.ModeFrom) {
	if ru.req.ReadOnly {
		return policy.ModeReadOnly, policy.ModeFromTask
	}
	own, from := ru.followed()
	if chosen != "" && (!byAgent || chosen.StricterThan(own)) {
		return chosen, policy.ModeFromSession
	}
	return own, from
}

// byAgent reports whether the agent that handed the conversation the task
// drives the stretch that runs in s, or spoke in it.
func (ru *run) byAgent(s Status) bool {
	if ru.req.Agent.Name == "" || !s.Running() {
		return false
	}
	ru.modeMu.Lock()
	heard := ru.heard
	ru.modeMu.Unlock()
	return heard || s.Stretches[len(s.Stretches)-1].By != ""
}

// withMode fills in the mode a status of the conversation runs in now.
func (ru *run) withMode(s Status) Status {
	s.ReadOnly = ru.req.ReadOnly
	m, from := ru.modeWith(s.Mode, ru.byAgent(s))
	s.Mode, s.ModeSet = m, from == policy.ModeFromSession
	return s
}

// SetMode makes m the mode of the conversation id, "" to follow its
// agent's or the default again. A stricter mode holds for the next action
// before the file has it, and an open approval it refuses is withdrawn; a
// looser one holds once the file has it. The model is told with its next
// request. A conversation on disk that the Runner does not hold is
// ErrNotLoaded: Open it first.
func (r *Runner) SetMode(id string, m policy.Mode) error {
	if m != "" && !m.Valid() {
		return ErrBadMode
	}
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		if _, ok := r.index.get(id); ok {
			return ErrNotLoaded
		}
		return ErrNotFound
	}
	ru.setting.Lock()
	defer ru.setting.Unlock()
	old := ru.chosen()
	if m == old {
		return nil
	}
	before, _ := ru.modeWith(old, false)
	after, _ := ru.modeWith(m, false)
	stricter := after.StricterThan(before)
	if !stricter {
		if err := ru.s.Record(modeRecord{Mode: m}.raw()); err != nil {
			return own(err)
		}
	}
	ru.modeMu.Lock()
	ru.mode = m
	ru.modeMu.Unlock()
	ru.update(func(st *runtime.Status[taskState]) { st.App.Mode = m })
	if r.opt.Server != nil {
		if task := ru.s.Status().Ref; task != "" {
			r.opt.Server.ModeChanged(task)
		}
	}
	if stricter {
		if err := ru.s.Record(modeRecord{Mode: m}.raw()); err != nil {
			return own(err)
		}
	}
	return nil
}

// modeNote tells the model, with the request about to go, the mode its
// actions run in: on the stretch's first request, and after a change.
func (s *stretch) modeNote() []agent.Message {
	ru := s.ru
	m, from := ru.modeNow(ru.req.Agent.Name != "" && s.by != "")
	if s.modeTold == m {
		return nil
	}
	s.modeTold = m
	exts := slices.DeleteFunc(slices.Clone(ru.def.Extensions), func(n string) bool { return !ru.r.offers(n) })
	return []agent.Message{{Kind: kindMode, Message: ai.UserText(modeText(m, from, exts)), Details: modeRecord{Mode: m}.raw()}}
}

// modeSentences are, by extension, what the mode lets its tools do without
// the person, for the mode note.
var modeSentences = map[string]func(policy.Mode) string{
	extPhone:    phoneModeSentence,
	extFiles:    filesModeSentence,
	extDatasets: datasetsModeSentence,
	extSubagent: subagentModeSentence,
	extJobs:     jobsModeSentence,
	extRPA:      rpaModeSentence,
}

// modeText is a mode note: the mode, where it comes from, and the sentence
// of each of exts that has one.
func modeText(m policy.Mode, from policy.ModeFrom, exts []string) string {
	var whose string
	switch from {
	case policy.ModeFromTask:
		whose = "this task was started read-only"
	case policy.ModeFromSession:
		whose = "the person chose it for this conversation"
	case policy.ModeFromAgent:
		whose = "the person's choice for this agent"
	default:
		whose = "the person's default"
	}
	text := fmt.Sprintf("Permission mode: %s (%s).", m.Name(), whose)
	for _, e := range exts {
		if f := modeSentences[e]; f != nil {
			if said := f(m); said != "" {
				text += " " + said
			}
		}
	}
	return text + " Only the person changes it."
}

// phoneModeSentence is what asks the person on the phone in mode m.
func phoneModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "Anything that would ask the person is refused, and so is every commit; type only into search fields."
	case policy.ModeRules:
		return "Payments, the person's ask rules and Automan's own checks ask the person."
	case policy.ModeAuto:
		return "Payments and Automan's own checks ask the person; their ask rules do not."
	case policy.ModeFull:
		return "Nothing asks the person; blocked apps and deny rules still refuse."
	}
	return ""
}
