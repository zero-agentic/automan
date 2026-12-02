package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A job that installs a file or clears an app's data does it as steps of the
// row, through the row's own session, so that each call passes the gateway's
// rules and the job's grant answers them: the file before a phone's first row,
// the app's data after each row, and as the next row's first step when the
// last row ended without it.

// phoneSetup is what the job did on one phone.
type phoneSetup struct {
	installed bool
	// dirty: a row used the app since its data was last cleared.
	dirty bool
}

// stageInstall puts the job's file in the phone's folder on the computer, where
// phone_app installs from, and returns its path there. The file must be the one
// the person picked: the grant covers its hash only.
func (r *Runner) stageInstall(job, device string, i *InstallSpec) (string, error) {
	var dir string
	if r.opt.Phones != nil {
		dir = r.opt.Phones.FilesDir(device)
	}
	if dir == "" {
		return "", errors.New("Automan keeps no folder on this computer to install from")
	}
	data, err := os.ReadFile(i.File)
	if err != nil {
		return "", err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != i.Hash {
		return "", errors.New("the file to install changed after it was picked")
	}
	rel := path.Join(filepath.ToSlash(jobDir(job)), "install", filepath.Base(i.File))
	dst := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	return rel, os.WriteFile(dst, data, 0o600)
}

// phoneApp calls phone_app in the row's session and reports why it did not
// settle, "" when it did.
func (ru *run) phoneApp(ctx context.Context, cs *sdk.ClientSession, args map[string]any, what string) string {
	args["device"] = ru.status().Device
	res := ru.call(ctx, cs, "phone_app", args)
	if res.isError || res.status != "settled" {
		return what + ": " + res.message()
	}
	return ""
}

// setupFor is the job's spec and what it did on the row's phone.
func (ru *run) setupFor() (jr *jobRun, spec JobSpec, st phoneSetup) {
	j := ru.req.job
	if j == nil {
		return nil, JobSpec{}, phoneSetup{}
	}
	if jr = ru.r.findJob(j.id); jr == nil {
		return nil, JobSpec{}, phoneSetup{}
	}
	jr.mu.Lock()
	defer jr.mu.Unlock()
	if p := jr.setup[ru.st.Device]; p != nil {
		st = *p
	}
	return jr, jr.job.Spec.clone(), st
}

// markSetup changes what the job did on the row's phone.
func (jr *jobRun) markSetup(device string, change func(*phoneSetup)) {
	jr.mu.Lock()
	defer jr.mu.Unlock()
	p := jr.setup[device]
	if p == nil {
		p = &phoneSetup{}
		jr.setup[device] = p
	}
	change(p)
}

// jobSetup does what a row starts with: installs the job's file when the
// phone has not had it from this job, and clears the app's data when the last
// row used it and did not clear it. It returns why a step failed.
func (ru *run) jobSetup(ctx context.Context, cs *sdk.ClientSession) string {
	jr, spec, st := ru.setupFor()
	if jr == nil {
		return ""
	}
	device := ru.status().Device
	if i := spec.Install; i != nil && !st.installed {
		rel, err := ru.r.stageInstall(ru.req.job.id, device, i)
		if err != nil {
			return "Could not install " + i.App.Name + ": " + err.Error()
		}
		if why := ru.phoneApp(ctx, cs, map[string]any{"action": "install", "paths": []string{rel},
			"intent": "Install " + i.App.Name + " for the batch task"}, "Could not install "+i.App.Name); why != "" {
			return why
		}
		jr.markSetup(device, func(p *phoneSetup) { p.installed = true })
	}
	if spec.ClearAfterRow {
		if st.dirty {
			if why := ru.clearApp(ctx, cs, spec); why != "" {
				return why
			}
		}
		jr.markSetup(device, func(p *phoneSetup) { p.dirty = true })
	}
	return ""
}

// clearApp clears the data of the app the job installed.
func (ru *run) clearApp(ctx context.Context, cs *sdk.ClientSession, spec JobSpec) string {
	jr, _, _ := ru.setupFor()
	why := ru.phoneApp(ctx, cs, map[string]any{"action": "clear", "app": spec.Install.App.ID,
		"intent": "Clear " + spec.Install.App.Name + "'s data after the row"}, "Could not clear "+spec.Install.App.Name+"'s data")
	if why == "" && jr != nil {
		jr.markSetup(ru.status().Device, func(p *phoneSetup) { p.dirty = false })
	}
	return why
}

// clearAfter clears the app's data after a row, before the row's session ends.
// A row that cannot clear leaves it for the next row's first step.
func (ru *run) clearAfter(cs *sdk.ClientSession) {
	_, spec, _ := ru.setupFor()
	if !spec.ClearAfterRow || spec.Install == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ru.clearApp(ctx, cs, spec)
}

// scrub takes the secret values of the row's job out of text: the model's own
// words, a summary, a note. It does nothing for a row of no job or a grant that
// ended, whose values are zeroed.
func (ru *run) scrub(text string) string {
	j := ru.req.job
	if j == nil || text == "" {
		return text
	}
	return ru.r.scrubFor(j.id, text)
}

// scrubFor takes the secret values of a job's table out of text.
func (r *Runner) scrubFor(job, text string) string {
	for _, m := range (jobGrants{r}).Masks(job) {
		m.Value.Open(func(plain string) error {
			if plain != "" {
				text = strings.ReplaceAll(text, plain, m.Value.Mask())
			}
			return nil
		})
	}
	return text
}

// seedMasks gives the transcript the job's secret values, so that no entry
// keeps one, whoever writes it.
func (ru *run) seedMasks() {
	j := ru.req.job
	ru.mu.Lock()
	rec := ru.rec
	ru.mu.Unlock()
	if j == nil || rec == nil {
		return
	}
	for _, m := range (jobGrants{ru.r}).Masks(j.id) {
		m.Value.Open(func(plain string) error { rec.addSecret(plain); return nil })
	}
}
