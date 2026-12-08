package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// A batch job's rows (AgentInfo.Job) are sessions of Automan's own agent
// whose questions the job's grant, which the person made before the job
// started (internal/operator), may answer: installing the job's file and
// clearing an app's data.

// Ask is a question the grant may answer in place of the person: the rule
// that asks, the operation, the app it concerns and, for an install or a
// clear that installs the app again, the package's signer and the SHA-256
// (hex) of the one file that goes on the phone; FileHash is empty for
// several files or a folder, which a grant should not cover. The gateway asks
// only for the rules in grantable, and never for the apps in grantNever.
type Ask struct {
	Rule             string
	Op               policy.Op
	App              screen.App
	Signer, FileHash string
}

// Jobs is what the gateway asks of the job runner. A gateway without Jobs
// (SetJobs) grants nothing.
type Jobs interface {
	// Covers reports whether the grant answers ask on device in place of
	// the person. It may be asked again for the same question and must
	// answer the same, until the grant ends.
	Covers(job, device string, ask Ask) bool
	// Allowed reports whether the person allowed ask for the current
	// attempt of the row, on device: they answered Allow to the row held
	// on that rule in that app. The gateway asks only when ask.Rule is the
	// only rule asking, and never about a payment, an uninstall, or a
	// finance or password-manager app (rowAllows).
	Allowed(job string, row int, device string, ask Ask) bool
}

// rowAllowedLine is the second line of the step a row's allowance allowed
// (Jobs.Allowed): "Allowed by the person for this row: “Commits” in
// Dinely". The client reads it back by its pattern (internal/gwtext).
func rowAllowedLine(rule string, app screen.App) string {
	return fmt.Sprintf("Allowed by the person for this row: “%s” in %s", rule, exemptionApp(app))
}

// rowNever are the categories of the apps whose questions a row's
// allowance never answers.
var rowNever = []string{policy.CatFinance, policy.CatPasswords}

// rowAllows reports whether the row of the lease's session has the
// person's allowance for the one rule in asks, about ask.App. It is false
// when several rules ask, for a payment (classes), an uninstall, and in
// finance and password-manager apps, whatever the job answers.
func (g *Gateway) rowAllows(l *lease, asks []string, classes map[string]policy.AskClass, ask Ask) bool {
	j, a := g.jobsOrNil(), l.session.agent
	if a.Job == "" || j == nil || len(asks) != 1 {
		return false
	}
	rule := asks[0]
	if classes[rule] == policy.AskPayment || rule == policy.RulePayments || rule == policy.RuleUninstall || ask.Op == policy.OpUninstall {
		return false
	}
	for _, c := range g.policy.Categories(ask.App) {
		if slices.Contains(rowNever, c) {
			return false
		}
	}
	ask.Rule = rule
	return j.Allowed(a.Job, a.Row, l.dev.id, ask)
}

// jobAllowedLine is the second line of the step a job's grant allowed in
// place of the person, so that Activity and history show who answered: "Allowed
// by the job's authorization: “credentials” in Dinely". The client reads it
// back by its pattern (internal/gwtext).
func jobAllowedLine(rule string, app screen.App) string {
	return fmt.Sprintf("Allowed by the job's authorization: “%s” in %s", rule, exemptionApp(app))
}

// grantable are the rules a job's grant may answer: installing the job's
// file and clearing an app's data. Every other rule, uninstalling among
// them, is the person's, and a question where one of them asks too goes to
// the person.
var grantable = []string{policy.RuleInstall, policy.RuleClear}

// grantNever are the categories of the apps whose questions no grant
// answers, whatever the person pre-answered.
var grantNever = []string{policy.CatFinance, policy.CatPasswords, policy.CatMessaging, policy.CatSystem, policy.CatSettings, policy.CatBlocked}

// jobCovers reports whether the job of the lease's session answers the
// question rule asks about ask.App in place of the person.
func (g *Gateway) jobCovers(l *lease, rule string, ask Ask) bool {
	j := g.jobsOrNil()
	if job := l.session.agent.Job; job == "" || j == nil || !slices.Contains(grantable, rule) {
		return false
	}
	for _, c := range g.policy.Categories(ask.App) {
		if slices.Contains(grantNever, c) {
			return false
		}
	}
	ask.Rule = rule
	return j.Covers(l.session.agent.Job, l.dev.id, ask)
}

// jobCoversAll reports whether the job answers every rule that asks.
func (g *Gateway) jobCoversAll(l *lease, asks []string, ask Ask) bool {
	if len(asks) == 0 {
		return false
	}
	for _, r := range asks {
		if !g.jobCovers(l, r, ask) {
			return false
		}
	}
	return true
}

// mergeKey is the key under which the client merges a job's approvals of
// actions (NeedView.Merge): its job, rule, tool and title. Other
// approvals (an agent's first connection, its own questions, handoffs)
// are never merged.
func mergeKey(info approval.Info) string {
	if info.Job == "" || info.Kind != approval.KindAction {
		return ""
	}
	return strings.Join([]string{info.Job, info.Rule, info.Binding.Tool, info.Title}, "\x00")
}

// fileSHA256 is the SHA-256 (hex) of the one regular file in paths, and ""
// for several files, a folder or a file that cannot be read.
func fileSHA256(paths []string) string {
	if len(paths) != 1 {
		return ""
	}
	if fi, err := os.Stat(paths[0]); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, err := os.ReadFile(paths[0])
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SetJobs sets the job runner the sessions of jobs ask. Nil sets none.
func (g *Gateway) SetJobs(j Jobs) {
	if j == nil {
		g.jobs.Store(nil)
		return
	}
	g.jobs.Store(&j)
}

func (g *Gateway) jobsOrNil() Jobs {
	if p := g.jobs.Load(); p != nil {
		return *p
	}
	return nil
}
