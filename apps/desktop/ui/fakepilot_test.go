package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// The rest of fakePilot's Pilot (ask_test.go): batch tasks and their
// phones.

// The fake runner changes tasks while they run, as operator.Runner does;
// what the person did lands in jobCalls.

func (f *fakePilot) call(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobCalls = append(f.jobCalls, fmt.Sprintf(format, args...))
}

func (f *fakePilot) calls() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.jobCalls, ",")
}

func (f *fakePilot) AddPhones(id string, devices []string) error {
	f.call("add-phones %s %v", id, devices)
	return nil
}

func (f *fakePilot) Rejoin(id, device string) error {
	f.call("rejoin %s %s", id, device)
	return nil
}

func (f *fakePilot) AddRows(id string, rows [][]string) error {
	f.call("add-rows %s %v", id, rows)
	return nil
}

func (f *fakePilot) SetConcurrency(id string, n int) error {
	f.call("concurrency %s %d", id, n)
	f.setJob(id, func(j *operator.Job) { j.Spec.Concurrency = n })
	return nil
}

func (f *fakePilot) SetJobMode(id string, m policy.Mode) error {
	f.call("mode %s %s", id, m)
	f.setJob(id, func(j *operator.Job) { j.Spec.Mode = m })
	return nil
}

func (f *fakePilot) JobMode(id string) (policy.Mode, bool) {
	j, ok := f.Job(id)
	return j.Spec.Mode, ok && j.Spec.Mode != ""
}

func (f *fakePilot) EditInstruction(id, text string, rerun bool) error {
	f.call("edit %s %v %s", id, rerun, text)
	return nil
}

func (f *fakePilot) ContinueJob(id string) error {
	f.call("continue %s", id)
	return nil
}

func (f *fakePilot) AcceptRow(id string, row int, values map[string]operator.Value) error {
	var parts []string
	for k, v := range values {
		parts = append(parts, k+"="+valueText(v))
	}
	slices.Sort(parts)
	f.call("accept %s %d %s", id, row, strings.Join(parts, ";"))
	return nil
}

func (f *fakePilot) AnswerHeld(id string, row int, allow bool) error {
	f.call("held %s %d %v", id, row, allow)
	return nil
}

// WriteBack adds an empty column for each field to the task's dataset, as
// the runner writes them, unless writeErr says no.
func (f *fakePilot) WriteBack(id string, fields []string, replace bool) (dataset.Written, error) {
	f.call("write-back %s %v %v", id, fields, replace)
	if f.writeErr != nil {
		return dataset.Written{}, f.writeErr
	}
	j, _ := f.Job(id)
	var ws []dataset.Write
	for _, name := range fields {
		ws = append(ws, dataset.Write{Column: name, Source: &dataset.Origin{Job: id, Title: j.Spec.Heading(), At: time.Now()}, Values: map[string]string{}})
	}
	return f.datasets.WriteColumns(j.Spec.Source.Dataset, ws)
}

func (f *fakePilot) UndoWriteBack(ds string) error {
	f.call("undo %s", ds)
	return f.datasets.Undo(ds)
}

// RemovePhone takes the phone out of the job, as the runner does.
func (f *fakePilot) RemovePhone(id, device string) error {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "remove "+id+" "+device)
	f.mu.Unlock()
	f.setJob(id, func(j *operator.Job) {
		for i, s := range j.Subs {
			if s.Device == device && s.State == operator.SubRunning {
				j.Subs[i].State = operator.SubStopped
			}
		}
	})
	return nil
}

// Queued counts the rows of live jobs bound to the phone that wait.
func (f *fakePilot) TargetOf(sel []string, group string) operator.Target {
	switch {
	case len(sel) > 0:
		return operator.Target{Phones: slices.Clone(sel)}
	case group != "":
		return operator.Target{Group: group}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return operator.Target{Phones: slices.Clone(f.idle)}
}

func (f *fakePilot) Queued(device string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, j := range f.jobList {
		for _, s := range j.Subs {
			if j.State.Live() && s.Device == device && (s.State == operator.SubQueued || s.State == operator.SubWaiting) {
				n++
			}
		}
	}
	return n
}
