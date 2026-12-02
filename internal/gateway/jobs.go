package gateway

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

// A batch job's rows (AgentInfo.Job) are sessions of Automan's own agent
// that may type the cells of the job's secret columns without ever having
// them: the agent names a column (Action.Column) and the gateway types the
// cell at the moment of typing, for the grant the person made before the
// job started (internal/harness). Everything Automan keeps and shows of the
// call holds the column's name.

// Mask is a secret value of a job's table and the column it comes from.
type Mask struct {
	Label string
	Value secret.Value
}

// Ask is a question the grant may answer in place of the person: the rule
// that asks, the operation, the app it concerns and, for an install, the
// package's signer and file hash.
type Ask struct {
	Rule             string
	Op               policy.Op
	App              screen.App
	Signer, FileHash string
}

// Jobs is what the gateway asks of the job runner. A gateway without Jobs
// (SetJobs) grants and masks nothing.
type Jobs interface {
	// Secret is the cell of row in column, for typing into app on device,
	// when the job's grant covers the column there, and false otherwise.
	Secret(job string, row int, column, device string, app screen.App) (secret.Value, bool)
	// Masks are every secret value of the job's table, longest first.
	Masks(job string) []Mask
	// Covers reports whether the grant answers ask on device in place of
	// the person.
	Covers(job, device string, ask Ask) bool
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

// columnJob is the job and row of the session, when it may type columns.
func (g *Gateway) columnJob(s *Session) (job string, row int, ok bool) {
	if s == nil || s.agent.Job == "" || g.jobsOrNil() == nil {
		return "", 0, false
	}
	return s.agent.Job, s.agent.Row, true
}

// checkColumn refuses a typed column outside a job's session, before
// anything touches the phone.
func (s *Session) checkColumn(a Action) *Result {
	if a.Column == "" {
		return nil
	}
	if _, _, ok := s.g.columnJob(s); !ok {
		return errResult(ErrInvalidArgument, "column is for the rows of a batch job's table; pass text.")
	}
	return nil
}

// columnSource resolves a typed column, for the driver call only: it asks
// the job again each time, so a grant that ended in the meantime types
// nothing. fg is the app in front when the action was prepared.
func (g *Gateway) columnSource(l *lease, a Action, fg screen.App) func() (secret.Value, bool) {
	job, row, ok := g.columnJob(l.session)
	if !ok {
		return nil
	}
	device := l.dev.id
	return func() (secret.Value, bool) {
		j := g.jobsOrNil()
		if j == nil {
			return secret.Value{}, false
		}
		return j.Secret(job, row, a.Column, device, fg)
	}
}

// columnRefusal is the result when the grant does not cover a column here.
func columnRefusal(column string) *Result {
	return &Result{Status: StatusBlocked, Message: fmt.Sprintf(
		"🔒%s cannot be typed here: the job's authorization does not cover this column in this app on this phone. Nothing was done.", column)}
}

// typeColumn types the column's cell, which exists as plain text only
// inside the driver call. An error of the driver that quotes it is masked.
func typeColumn(p *prep, a Action, typ func(plain string) error) error {
	if p.column == nil {
		return errors.New("typing a column needs a job")
	}
	v, ok := p.column()
	if !ok {
		return errors.New("the job's authorization ended before the column was typed")
	}
	return v.Open(func(plain string) error {
		err := typ(plain)
		if err == nil || plain == "" {
			return err
		}
		return maskedError{err: err, text: strings.ReplaceAll(err.Error(), plain, v.Mask())}
	})
}

// maskedError is an error with its text masked and its chain whole.
type maskedError struct {
	err  error
	text string
}

func (e maskedError) Error() string { return e.text }
func (e maskedError) Unwrap() error { return e.err }
