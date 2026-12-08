package operator

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/apppkg"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// A job's grant is the person's answer, given once before the job starts, to
// the questions its rows would ask twenty times: installing its file on each
// phone, and clearing that app's data after each row. It answers those and
// nothing else (gateway.Jobs); a revoked grant, the job's end, 24 hours or
// quitting end it. A job whose grant ended pauses, and Resume asks the
// person again.

// ErrNotAPK: a job installs one .apk.
var ErrNotAPK = errors.New("harness: a job installs one .apk")

// NotAndroidError: a job installs a file or clears an app's data, which only
// an Android phone takes from a job (an .apk goes on it, and its data is
// cleared), and this phone is not one.
type NotAndroidError struct{ Device, Name string }

func (e *NotAndroidError) Error() string {
	return "harness: a job that installs or clears needs Android phones, and " + e.Name + " (" + e.Device + ") is not one"
}

// androidOnly refuses a job that installs or clears on a phone that is not
// an Android. It looks only at the phones the gateway lists.
func (r *Runner) androidOnly(spec JobSpec) error {
	if spec.Install == nil || r.opt.Phones == nil {
		return nil
	}
	for _, d := range r.opt.Phones.Devices() {
		if d.Info.Platform != "android" && slices.Contains(spec.Target.Phones, d.Info.ID) {
			return &NotAndroidError{Device: d.Info.ID, Name: d.Info.Name}
		}
	}
	return nil
}

// defaultGrantLife is the longest a grant lasts (Options.GrantLife).
const defaultGrantLife = 24 * time.Hour

// InstallSpec is the file a job installs on each phone, read when the person
// picks it: the grant answers an install of that very file.
type InstallSpec struct {
	File    string     `json:"file"` // absolute path
	App     screen.App `json:"app"`
	Version string     `json:"version,omitempty"`
	// Signer is the key the package is signed with, as the phone's driver
	// reports it (the certificate's SHA-256).
	Signer string `json:"signer"`
	// Hash is the file's SHA-256, in hex: the grant covers an install of a
	// file with this hash and no other.
	Hash string `json:"hash"`
}

// ReadInstall reads an .apk for a job to install.
func ReadInstall(file string) (InstallSpec, error) {
	if !apppkg.IsAPK(file) {
		return InstallSpec{}, ErrNotAPK
	}
	a, err := apppkg.ReadAPK(file)
	if err != nil {
		return InstallSpec{}, err
	}
	if a.Split != "" {
		return InstallSpec{}, ErrNotAPK
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return InstallSpec{}, err
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return InstallSpec{}, err
	}
	sum := sha256.Sum256(data)
	return InstallSpec{File: abs, App: screen.App{ID: a.Package, Name: a.Name()}, Version: a.Version(), Signer: a.Signer.SHA256, Hash: hex.EncodeToString(sum[:])}, nil
}

// Grant is what the person authorizes for a job.
type Grant struct {
	Job     string
	Devices []string     // the phones of the job
	Install *InstallSpec // the file installed on each phone before its first row
	// Clear is clearing the installed app's data after each row.
	Clear   bool
	Expires time.Time // the job's end, at most 24 hours after it starts
}

// Plan is what the grant card shows before a job starts.
type Plan struct {
	Grant Grant
	Rows  int
}

// Needed reports whether the job needs the person's authorization: it
// installs a file or clears an app's data. A job that does neither starts
// with no card.
func (p Plan) Needed() bool { return p.Grant.Install != nil || p.Grant.Clear }

// PlanJob is what the grant for the spec would be, and nothing done: no
// phone touched. It is the card's content.
func (r *Runner) PlanJob(spec JobSpec) (Plan, error) {
	res, err := r.Resolve(spec)
	if err != nil {
		return Plan{}, err
	}
	spec.Target.Phones = res.Phones
	if err := r.androidOnly(spec); err != nil {
		return Plan{}, err
	}
	return planOf(spec, res), nil
}

func planOf(spec JobSpec, res Resolved) Plan {
	g := Grant{Devices: slices.Clone(res.Phones), Clear: spec.ClearAfterRow}
	if spec.Install != nil {
		i := *spec.Install
		g.Install = &i
	}
	return Plan{Grant: g, Rows: len(res.Rows)}
}

// needsGrant reports whether the job cannot run without a grant.
func (j Job) needsGrant() bool { return j.Spec.NeedsGrant() }

// NeedsGrant reports whether the spec cannot run without a grant: it
// installs a file or clears an app's data. A schedule cannot start such a
// job.
func (s JobSpec) NeedsGrant() bool { return s.Install != nil || s.ClearAfterRow }

// grantRun is a grant in memory.
type grantRun struct {
	Grant
	mu    sync.Mutex
	ended bool
	timer *time.Timer
}

// live reports whether the grant still answers.
func (g *grantRun) live() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.ended && time.Now().Before(g.Expires)
}

// end ends the grant; it reports whether it was live.
func (g *grantRun) end() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended {
		return false
	}
	g.ended = true
	if g.timer != nil {
		g.timer.Stop()
	}
	return true
}

// authorize makes the grant of the plan for a job.
func (r *Runner) authorize(job string, plan Plan) *grantRun {
	gr := &grantRun{Grant: plan.Grant}
	gr.Job = job
	gr.Expires = time.Now().Add(r.opt.GrantLife)
	gr.timer = time.AfterFunc(r.opt.GrantLife, func() { r.endGrant(gr) })
	return gr
}

// liveGrant returns the job's grant while it answers.
func (r *Runner) liveGrant(job string) *grantRun {
	jr := r.findJob(job)
	if jr == nil {
		return nil
	}
	jr.mu.Lock()
	gr := jr.grant
	jr.mu.Unlock()
	if gr == nil || !gr.live() {
		return nil
	}
	return gr
}

// Grants returns the grants that answer now, for Settings › Safety.
func (r *Runner) Grants() []Grant {
	var out []Grant
	for _, jr := range r.allJobs() {
		if gr := jr.currentGrant(); gr != nil && gr.live() {
			g := gr.Grant
			g.Devices = slices.Clone(g.Devices)
			if g.Install != nil {
				i := *g.Install
				g.Install = &i
			}
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b Grant) int { return strings.Compare(a.Job, b.Job) })
	return out
}

// RevokeGrant ends a job's grant: the rows that run stop and the job pauses.
// Resume asks the person again.
func (r *Runner) RevokeGrant(job string) {
	if jr := r.findJob(job); jr != nil {
		jr.endGrant(jr.currentGrant())
	}
}

// endGrant ends gr, whose job is gr.Job: its own timer, the person.
func (r *Runner) endGrant(gr *grantRun) {
	if jr := r.findJob(gr.Job); jr != nil {
		jr.endGrant(gr)
		return
	}
	gr.end()
}

// endGrants ends every grant (Close).
func (r *Runner) endGrants() {
	for _, jr := range r.allJobs() {
		jr.currentGrant().end()
	}
}

func (jr *jobRun) currentGrant() *grantRun {
	jr.mu.Lock()
	defer jr.mu.Unlock()
	return jr.grant
}

// endGrant ends gr, the job's grant. While the job lives it pauses first and
// the rows that run stop, their phones no longer covered, and only then does
// the grant end: such a row is Interrupted, and runs again when the job goes
// on. It does nothing for a grant the job no longer holds.
func (jr *jobRun) endGrant(gr *grantRun) {
	if gr == nil {
		return
	}
	jr.mu.Lock()
	var rows []*conversation
	var devices []string
	if jr.grant == gr && jr.job.State.Live() {
		jr.revoked, jr.dirty = true, true
		if jr.job.State == JobRunning {
			jr.job.State = JobPaused
		}
		for i, sess := range jr.runs {
			jr.cut[i] = true
			rows = append(rows, sess)
			devices = append(devices, jr.job.Subs[i].Device)
		}
	}
	jr.mu.Unlock()
	for i, sess := range rows {
		if jr.r.opt.Phones != nil {
			jr.r.opt.Phones.Stop(devices[i])
		}
		sess.Stop()
	}
	gr.end()
	jr.poke()
	jr.r.notify()
}

// regrant makes the new grant for a job that goes on after its grant ended or
// Automan restarted, or for one the person confirms: nil when the job needs
// none. The job does not hold the grant until its caller installs it
// (installGrantLocked); a caller that does not ends it.
func (r *Runner) regrant(jr *jobRun) *grantRun {
	if !jr.snapshot().NeedsGrant {
		return nil
	}
	jr.mu.Lock()
	j := cloneJob(jr.job)
	jr.mu.Unlock()
	return r.regrantFor(j)
}

// regrantFor makes the grant for the job j, its phones and rows as they are
// now.
func (r *Runner) regrantFor(j Job) *grantRun {
	return r.authorize(j.ID, planOf(j.Spec, Resolved{Phones: j.Spec.Target.Phones, Rows: j.Rows}))
}

// installGrantLocked makes gr the job's grant, when there is one, and returns
// the grant it replaced, for the caller to end once the lock is free. The
// caller holds jr.mu.
func (jr *jobRun) installGrantLocked(gr *grantRun) (old *grantRun) {
	if gr == nil {
		return nil
	}
	old, jr.grant = jr.grant, gr
	return old
}

// jobGrants answers the gateway's questions for the jobs' rows
// (gateway.Jobs).
type jobGrants struct{ r *Runner }

var _ gateway.Jobs = jobGrants{}

// of is the job's grant when it is live and made for the phone.
func (j jobGrants) of(job, device string) *grantRun {
	gr := j.r.liveGrant(job)
	if gr == nil || !slices.Contains(gr.Devices, device) {
		return nil
	}
	return gr
}

// Covers implements gateway.Jobs: installing the file the person picked, and
// clearing the data of the app it installs. The same question always has the
// same answer until the grant ends.
func (j jobGrants) Covers(job, device string, ask gateway.Ask) bool {
	gr := j.of(job, device)
	if gr == nil {
		return false
	}
	switch ask.Rule {
	case policy.RuleInstall:
		i := gr.Install
		return i != nil && ask.Op == policy.OpInstall && ask.App.ID == i.App.ID && ask.Signer == i.Signer && ask.FileHash != "" && ask.FileHash == i.Hash
	case policy.RuleClear:
		i := gr.Install
		if i == nil || !gr.Clear || ask.Op != policy.OpClear || ask.App.ID != i.App.ID {
			return false
		}
		// A phone that clears by installing again asks with the file.
		return ask.FileHash == "" || ask.FileHash == i.Hash && ask.Signer == i.Signer
	}
	return false
}
