package policy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/screen"
)

// Mode is a permission mode: what asks the person, for one chat or agent.
// The rules file holds the default (File.Mode).
type Mode string

// Modes, from the strictest.
const (
	// ModeReadOnly refuses what would ask, every detected commit and
	// typing outside search fields.
	ModeReadOnly Mode = "read_only"
	// ModeRules asks about payments, the person's ask rules and
	// Automan's own asks.
	ModeRules Mode = "rules"
	// ModeAuto asks about payments and Automan's own asks.
	ModeAuto Mode = "auto"
	// ModeFull asks nothing.
	ModeFull Mode = "full"
)

// Modes lists the modes, from the strictest.
var Modes = []Mode{ModeReadOnly, ModeRules, ModeAuto, ModeFull}

// Valid reports whether m is one of Modes.
func (m Mode) Valid() bool { return slices.Contains(Modes, m) }

// StricterThan reports whether m is stricter than n; both are valid.
func (m Mode) StricterThan(n Mode) bool {
	return slices.Index(Modes, m) < slices.Index(Modes, n)
}

// Unlocks reports whether a task in m has its locked phone unlocked with
// the saved PIN without asking: Auto and Full access.
func (m Mode) Unlocks() bool { return m == ModeAuto || m == ModeFull }

// ParseMode parses a mode; "" and unknown values are not one.
func ParseMode(s string) (Mode, bool) {
	m := Mode(strings.TrimSpace(s))
	return m, m.Valid()
}

// Name is the mode as people read it: "Read only", "Full access".
func (m Mode) Name() string {
	switch m {
	case ModeReadOnly:
		return "Read only"
	case ModeRules:
		return "Rules"
	case ModeAuto:
		return "Auto"
	case ModeFull:
		return "Full access"
	}
	return string(m)
}

// ModeFrom says where an action's mode comes from.
type ModeFrom int

// Where a mode comes from, from the widest.
const (
	ModeFromDefault ModeFrom = iota // rules.yaml
	ModeFromAgent                   // Settings › Agents
	ModeFromSession                 // the chat's own choice
	ModeFromTask                    // the agent asked for a read-only task
)

// AskClass is what kind of ask a rule makes, which decides the modes that
// lift it.
type AskClass int

// Ask classes.
const (
	// AskFixed is Automan's own ask; Full access lifts it.
	AskFixed AskClass = iota
	// AskPayment is RulePayments; Full access lifts it.
	AskPayment
	// AskPerson is an ask rule of the person's; Auto and Full access lift
	// it.
	AskPerson
)

// Lifts reports whether mode m lifts an ask of class c.
func (m Mode) Lifts(c AskClass) bool {
	switch m {
	case ModeFull:
		return true
	case ModeAuto:
		return c == AskPerson
	}
	return false
}

// OpRead is reading what the screen does not show: an app's logs, the
// phone's network traffic, a task's recordings. Its asks stay asks under
// Read only.
const OpRead Op = "read"

// Settle applies the action's mode (Input.Mode) to a verdict of Evaluate,
// to which the gateway may have added asks of its own, then the person's
// Always allow answers in the app and their standing answer for grant (a
// zero Grant has none). It is the only way to an approval. A deny stays
// one; an empty mode lifts nothing.
func (e *Engine) Settle(v Verdict, in Input, g Grant) Verdict {
	if v.Decision == Deny {
		return v
	}
	app := in.App
	if in.Op == OpLaunch || in.Op.AppChange() {
		app = in.Launch
	}
	if in.Mode == ModeReadOnly {
		if d, refused := readOnlyVerdict(v, in, app); refused {
			return d
		}
	}
	if v.Decision != Ask {
		return v
	}
	var rest, lifted []string
	for _, r := range v.Asks {
		if in.Mode.Lifts(v.AskClasses[r]) {
			lifted = append(lifted, r)
		} else {
			rest = append(rest, r)
		}
	}
	if len(lifted) > 0 {
		v.Lifted, v.LiftedBy = lifted, in.Mode
		v = v.asking(rest, app)
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	v = e.liftLocked(v, app)
	if v.Decision == Ask && slices.Contains(v.Asks, g.Rule) && e.heldLocked(g) {
		v = v.asking(slices.DeleteFunc(slices.Clone(v.Asks), func(r string) bool { return r == g.Rule }), app)
	}
	return v
}

// asking is v left with the asks rest: Allow when none is left.
func (v Verdict) asking(rest []string, app screen.App) Verdict {
	if len(rest) == 0 {
		v.Decision, v.Rule, v.Asks, v.Reason = Allow, "", nil, ""
		return v
	}
	if v.Rule != rest[0] {
		v.Rule = rest[0]
		v.Reason = askReason(v, app)
	}
	v.Asks = rest
	return v
}

// readOnlyVerdict refuses what Read only refuses: whatever would ask
// (but reads), any detected commit, typing outside a search field, and
// stopping an app that is not a development build.
func readOnlyVerdict(v Verdict, in Input, app screen.App) (Verdict, bool) {
	why, fix := modeWhy(in)
	deny := func(reason string) (Verdict, bool) {
		return Verdict{Decision: Deny, Rule: RuleReadOnly, Kinds: v.Kinds, Reason: reason + " " + fix}, true
	}
	switch {
	case v.Decision == Ask && in.Op != OpRead:
		return deny(fmt.Sprintf("%s, and this would need approval (%s).", why, v.Rule))
	case len(v.Kinds) > 0:
		return deny(fmt.Sprintf("%s, and this action commits something (%s).", why, kindList(v.Kinds)))
	case in.Op == OpType && !IsSearchBox(in.Target, in.Screen):
		return deny(why + ": the agent may type only into search fields.")
	case in.Op == OpStop && !in.DevBuild:
		return deny(fmt.Sprintf("%s: agents can stop only development builds of apps, and %s is not one.", why, appName(app)))
	}
	return v, false
}

// modeWhy says where an action's mode comes from and what changes it, for
// a refusal. phone_request_approval changes none of it (GitHub issue
// #156).
func modeWhy(in Input) (why, fix string) {
	name := in.Mode.Name()
	switch in.ModeFrom {
	case ModeFromTask:
		why, fix = "This task is read-only, as the agent asked in phone_connect", "To do more, connect again for a new task without read_only."
	case ModeFromSession:
		why, fix = fmt.Sprintf("The person set this conversation to %s", name), "The person can change the mode in the conversation's message box in Automan."
	case ModeFromAgent:
		why, fix = fmt.Sprintf("The person set this agent to %s in Automan's Settings › Agents", name), "The person can change it there."
	default:
		why, fix = fmt.Sprintf("%s is the default mode in Automan's Settings › Safety", name), "The person can change it there, or give this agent a mode of its own in Settings › Agents."
	}
	return why, fix + " Asking with phone_request_approval does not change it."
}
