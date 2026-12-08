package operator

import (
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// A row of a job nobody watches that asks the person and gets no answer in
// time is held: its attempt ends, its phone goes to other work, and the row
// waits for the person's answer until Held.Until (AnswerHeld). Allowed, the
// row runs again with what they allowed, for that attempt only.

// heldOf is what an attempt of a row that ended left unanswered, with the
// screen as it asked saved in the row's folder; nil when nothing was.
func (r *Runner) heldOf(taskID, job string, row, attempt int, device string, wait time.Duration) *Held {
	if r.opt.Unanswered == nil || taskID == "" {
		return nil
	}
	u, ok := r.opt.Unanswered(taskID)
	if !ok {
		return nil
	}
	h := &Held{Rule: u.Rule, App: u.App, Title: u.Title, Until: time.Now().Add(wait)}
	if u.Screenshot != nil && r.opt.Phones != nil {
		if dir := r.opt.Phones.FilesDir(device); dir != "" {
			rel := fmt.Sprintf("%s/held-%d.png", rowDir(job, row), attempt)
			if err := savePNG(filepath.Join(dir, filepath.FromSlash(rel)), u.Screenshot); err != nil {
				log.Printf("harness: saving the screen of a held row: %v", err)
			} else {
				h.Shot = rel
			}
		}
	}
	return h
}

func savePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// AnswerHeld answers a held row before its time is up. allow queues a new
// attempt, on any phone of the job, which is told what the held one
// reported and may do what it was held for, in that app; deny ends the row
// failed.
func (r *Runner) AnswerHeld(id string, row int, allow bool) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	i := slices.IndexFunc(jr.job.Subs, func(s SubTask) bool { return s.Row == row && s.State == SubHeld })
	switch {
	case i < 0 || jr.job.Planned():
		jr.mu.Unlock()
		return ErrRowState
	case !jr.job.State.Live() && jr.job.State != JobInterrupted:
		jr.mu.Unlock()
		return ErrJobState
	}
	s := &jr.job.Subs[i]
	if s.Held == nil || !time.Now().Before(s.Held.Until) {
		jr.mu.Unlock()
		return ErrRowState
	}
	s.State = SubFailed
	if allow {
		n := s.next()
		n.Allow = &Allowance{Rule: s.Held.Rule, App: s.Held.App}
		jr.job.Subs = append(jr.job.Subs, n)
	}
	jr.dirty = true
	jr.mu.Unlock()
	jr.save()
	jr.poke()
	r.notify()
	return nil
}

// allowanceOf is what the person allowed the attempt of the row that runs on
// the phone.
func (r *Runner) allowanceOf(job string, row int, device string) *Allowance {
	jr := r.findJob(job)
	if jr == nil {
		return nil
	}
	jr.mu.Lock()
	defer jr.mu.Unlock()
	for i := range jr.runs {
		if s := jr.job.Subs[i]; s.Row == row && s.Device == device && s.Allow != nil {
			a := *s.Allow
			return &a
		}
	}
	return nil
}

// neverAllowed are the rules an allowance never answers.
var neverAllowed = []string{policy.RulePayments, policy.RuleUninstall, policy.RuleFinance, policy.RulePasswords}

// Allowed implements gateway.Jobs: the rule the person allowed, in the app,
// for the attempt of the row that runs on the phone (AnswerHeld). It never
// answers payments, uninstalls, finance apps or password managers.
func (j jobGrants) Allowed(job string, row int, device string, ask gateway.Ask) bool {
	if slices.Contains(neverAllowed, ask.Rule) {
		return false
	}
	a := j.r.allowanceOf(job, row, device)
	return a != nil && a.Rule == ask.Rule && (a.App == ask.App.ID || a.App != "" && a.App == ask.App.Name)
}
