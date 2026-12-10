package gateway

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// A blocked app can be allowed for one task. When an
// agent opens a finance app, or one the person blocked, the launch asks the
// person instead of being refused: "Allow for this task" lets the agent
// open that app and read its screen until the task ends, and Settings stay
// as they are. It asks in every mode. Everything the rules and the task's
// mode ask about still asks there, scopes still hold, and Automan keeps no pictures, recording or
// screen text of it: history has the steps only. Its text that only the
// pixels show is read by OCR from a picture the driver keeps in memory
// and drops (mayCapture); the agent gets the text, never a screenshot. A
// refusal holds for the rest of the task. Password managers are never
// offered: their screens are passwords.

// liftable reports whether the person may allow a blocked app for a task,
// and names the rule that blocks it.
func (g *Gateway) liftable(app screen.App) (string, bool) {
	rule, blocked := g.policy.Blocked(app)
	if !blocked {
		return "", false
	}
	cats := g.policy.Categories(app)
	if slices.Contains(cats, policy.CatPasswords) {
		return rule, false
	}
	return rule, slices.Contains(cats, policy.CatFinance) || slices.Contains(cats, policy.CatBlocked)
}

// allowsLocked reports whether the person allowed app for the lease's task
// although a rule blocks it.
func allowsLocked(l *lease, app screen.App) bool {
	if l == nil {
		return false
	}
	return slices.ContainsFunc(l.unblocked, func(a screen.App) bool { return sameApp(a, app) })
}

// allows is allowsLocked for callers without Gateway.mu.
func (g *Gateway) allows(l *lease, app screen.App) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return allowsLocked(l, app)
}

// frontLocked is the app whose rules apply to a read showing app: app, or
// when the read names none, the app the last read that named one named. A
// blocked app stays hidden and refused while reads cannot name it (the iOS
// driver forgets the app in front after 30 s, an Android overlay names no
// package) until a read names an app again. Callers hold g.mu.
func frontLocked(d *device, app screen.App) screen.App {
	if app.ID == "" && app.Name == "" {
		return d.named
	}
	return app
}

// hiddenBy returns the rule that hides a screen showing app from the
// lease's task: one that blocks frontLocked's app, unless the person
// allowed that app for the task.
func (g *Gateway) hiddenBy(l *lease, app screen.App) (string, bool) {
	g.mu.Lock()
	app = frontLocked(l.dev, app)
	allowed := allowsLocked(l, app)
	g.mu.Unlock()
	rule, blocked := g.policy.Blocked(app)
	return rule, blocked && !allowed
}

// unblockAsk turns the refusal of a launch of a blocked app into a
// question for the person, when they may allow the app for the task and
// have not refused it in this task. It marks p so the approval knows.
func (g *Gateway) unblockAsk(l *lease, p *prep, v policy.Verdict) (policy.Verdict, bool) {
	if v.Decision != policy.Deny || v.Scope || p.input.Op != policy.OpLaunch || p.url {
		return v, false
	}
	app := p.input.Launch
	rule, ok := g.liftable(app)
	if !ok || rule != v.Rule {
		return v, false
	}
	g.mu.Lock()
	kept := slices.ContainsFunc(l.kept, func(a screen.App) bool { return sameApp(a, app) })
	g.mu.Unlock()
	if kept {
		v.Reason = fmt.Sprintf("%s is blocked by the rule %q, and the person kept it blocked for this task.", appLabel(app), rule)
		return v, false
	}
	p.unblock = true
	return policy.Verdict{Decision: policy.Ask, Rule: rule, Kinds: v.Kinds, Asks: []string{rule},
		Reason: fmt.Sprintf("%s is blocked by the rule %q; the person can allow it for this task.", appLabel(app), rule)}, true
}

// unblockedMessage tells the agent what allowing a blocked app gave it.
func unblockedMessage(app screen.App) string {
	return fmt.Sprintf("The person allowed %s for this task: you may open it and read its screen until the task ends. "+
		"Whatever their rules ask about still asks, and you get no screenshots of it: text that only its pixels show comes as ocr lines.", appLabel(app))
}

// blockedShotMessage answers a screenshot asked for on a blocked app the
// person allowed for the task; readsText says whether the phone reads
// text from the screen's pixels on this computer.
func blockedShotMessage(readsText bool) string {
	msg := "No screenshot: Automan gives no pictures of a blocked app, also when the person allows it for the task."
	if readsText {
		msg += " Text that only its pixels show comes as ocr lines, read from a picture Automan does not keep."
	}
	return msg
}

// isUnblock reports whether an approval asks to allow a blocked app for the
// task (NeedView.Unblock).
func isUnblock(info approval.Info) bool {
	snap, ok := info.Data.(*snapshot)
	return ok && info.Kind == approval.KindAction && snap.unblock
}

// agentRequest is what an agent's first connection asked for.
type agentRequest struct {
	readOnly bool     // phone_connect read_only
	apps     []string // phone_connect apps
}

// askedReadOnly reports whether an agent's first connection asked to only
// browse and read (NeedView.ReadOnly).
func askedReadOnly(info approval.Info) bool {
	r, ok := info.Data.(agentRequest)
	return ok && info.Kind == approval.KindAgent && r.readOnly
}

// askedApps returns the apps an agent's first connection named for its
// task (NeedView.Apps).
func askedApps(info approval.Info) []string {
	r, ok := info.Data.(agentRequest)
	if !ok || info.Kind != approval.KindAgent {
		return nil
	}
	return r.apps
}

// The card shows what the agent wrote, so it is bounded: maxAskedApps of
// the apps it named, none longer than maxAskedApp, which no name or id is.
const (
	maxAskedApps = 20
	maxAskedApp  = 100 // characters
)

// cleanApps returns the apps an agent named for its task as the card gets
// them: trimmed, without empty, repeated or overlong ones, maxAskedApps at
// most.
func cleanApps(apps []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range apps {
		a = strings.TrimSpace(a)
		k := strings.ToLower(a)
		if a == "" || seen[k] || utf8.RuneCountInString(a) > maxAskedApp || len(out) == maxAskedApps {
			continue
		}
		seen[k] = true
		out = append(out, a)
	}
	return out
}
