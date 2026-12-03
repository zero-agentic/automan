package ui

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/harness"
	"github.com/zero-agentic/automan/internal/secret"
)

// Why a dataset, a batch task or a template was refused, in the app's words.
// errorTable is the one place that maps the typed errors of internal/dataset
// and internal/harness that reach these pages to their labels, and, for the
// form of a batch task, to the part of it they are about (errors_test.go
// fails for an exported error that is in neither the table nor its list of
// those shown elsewhere).

// errPlace is the part of the batch task form a reason is shown under.
type errPlace int

const (
	placeStart errPlace = iota // under the buttons
	placeSteps
	placeTitle
	placePhones
	placeRun
	placeData
	placeAgent
)

// errEntry maps the errors that match to their label. text is "" for the
// person's own Cancel, which says nothing.
type errEntry struct {
	match func(error) bool
	place errPlace
	text  func(a *app, err error) string
}

// sentinel is the entry of a sentinel error.
func sentinel(target error, place errPlace, text func(*app, error) string) errEntry {
	return errEntry{func(err error) bool { return errors.Is(err, target) }, place, text}
}

// typed is the entry of an error type.
func typed[T error](place errPlace, text func(*app, T) string) errEntry {
	return errEntry{
		func(err error) bool { var t T; return errors.As(err, &t) },
		place,
		func(a *app, err error) string { var t T; errors.As(err, &t); return text(a, t) },
	}
}

// label is a text that needs nothing of the error.
func label(f func() string) func(*app, error) string { return func(*app, error) string { return f() } }

// silent is the label of what the person chose, or what the caller answers.
func silent(*app, error) string { return "" }

// after is what follows a sentinel's own text in err: "harness: a phone of
// the job is in another job: <device>".
func after(err, target error) string {
	return strings.TrimPrefix(err.Error(), target.Error()+": ")
}

var errorTable = []errEntry{
	sentinel(secret.ErrCancelled, placeStart, silent),
	sentinel(context.Canceled, placeStart, silent),
	sentinel(harness.ErrNoModel, placeStart, silent),

	// datasets
	sentinel(dataset.ErrNotFound, placeData, label(locales.DatasetsErrNotFound)),
	sentinel(dataset.ErrNameTaken, placeData, label(locales.DatasetsErrNameTaken)),
	sentinel(dataset.ErrFull, placeData, label(func() string { return locales.DatasetsErrFull(dataset.MaxDatasets) })),
	sentinel(dataset.ErrNoFolder, placeData, label(locales.DatasetsErrNoFolder)),
	sentinel(dataset.ErrName, placeData, label(func() string { return locales.DatasetsErrName(dataset.MaxName) })),
	sentinel(dataset.ErrColumnName, placeData, label(func() string { return locales.DatasetsErrColumnName(dataset.MaxColumnName) })),
	sentinel(dataset.ErrDuplicateColumn, placeData, label(locales.DatasetsErrDuplicateColumn)),
	sentinel(dataset.ErrNoColumns, placeData, label(locales.DatasetsErrNoColumns)),
	sentinel(dataset.ErrTooManyColumns, placeData, label(func() string { return locales.DatasetsErrTooManyColumns(dataset.MaxColumns) })),
	sentinel(dataset.ErrTooManyRows, placeData, label(func() string { return locales.DatasetsErrTooManyRows(dataset.MaxRows) })),
	sentinel(dataset.ErrCell, placeData, label(func() string { return locales.DatasetsErrCell(dataset.MaxCell) })),
	sentinel(dataset.ErrIndex, placeData, label(locales.DatasetsErrIndex)),
	sentinel(dataset.ErrRagged, placeData, label(locales.DatasetsErrRagged)),
	sentinel(dataset.ErrCellKind, placeData, label(locales.DatasetsErrCellKind)),
	sentinel(dataset.ErrSecretShort, placeData, label(func() string { return locales.DatasetsErrSecretShort(dataset.MinSecret) })),
	sentinel(dataset.ErrLocked, placeData, label(locales.DatasetsErrLocked)),
	sentinel(dataset.ErrSecrets, placeData, label(locales.DatasetsErrSecrets)),
	sentinel(dataset.ErrNoSecrets, placeData, label(locales.DatasetsErrNoSecrets)),
	sentinel(dataset.ErrNoKeychain, placeData, label(locales.DatasetsErrNoKeychain)),
	sentinel(dataset.ErrKeyGone, placeData, label(locales.DatasetsErrKeyGone)),
	sentinel(dataset.ErrBlob, placeData, label(locales.DatasetsErrBlob)),
	sentinel(dataset.ErrChanged, placeData, label(locales.DatasetsErrChanged)),
	sentinel(dataset.ErrBinary, placeData, label(locales.DatasetsErrBinary)),
	sentinel(dataset.ErrEmpty, placeData, label(locales.DatasetsErrEmpty)),
	sentinel(dataset.ErrFormat, placeData, label(locales.DatasetsErrFormat)),
	sentinel(dataset.ErrRule, placeData, label(locales.DatasetsErrRule)),
	sentinel(dataset.ErrNoMatch, placeData, label(locales.DatasetsErrNoMatch)),
	sentinel(errTooBig, placeData, label(func() string { return locales.DatasetsErrTooBig(maxImport >> 20) })),

	// the form of a batch task
	sentinel(harness.ErrNoSteps, placeSteps, label(locales.JobsErrNoSteps)),
	sentinel(harness.ErrTooManySteps, placeSteps, label(func() string { return locales.JobsErrTooManySteps(harness.MaxSpecSteps) })),
	sentinel(harness.ErrStepText, placeSteps, label(func() string { return locales.JobsErrStepText(harness.MaxStepText) })),
	typed(placeSteps, func(_ *app, e *harness.UnknownVariableError) string { return locales.JobsErrUnknownVariable(e.Name) }),
	sentinel(harness.ErrTitle, placeTitle, label(func() string { return locales.JobsErrTitle(harness.MaxTitle) })),
	sentinel(harness.ErrNoPhones, placePhones, label(locales.JobsErrNoPhones)),
	sentinel(harness.ErrPhone, placePhones, label(locales.JobsErrPhoneGone)),
	sentinel(harness.ErrPhoneGone, placePhones, label(locales.JobsErrPhoneGone)),
	sentinel(harness.ErrPhoneInJob, placePhones, func(a *app, err error) string {
		return locales.JobsErrPhoneInJob(a.phoneName(after(err, harness.ErrPhoneInJob)))
	}),
	sentinel(harness.ErrBusy, placePhones, label(locales.JobsErrBusy)),
	typed(placePhones, func(a *app, e *harness.NotAndroidError) string {
		return locales.JobsErrNotAndroid(cmp.Or(e.Name, a.phoneName(e.Device)))
	}),
	sentinel(harness.ErrLimits, placeRun, label(locales.JobsErrLimit)),
	sentinel(harness.ErrRetry, placeRun, label(func() string { return locales.JobsErrRetry(harness.MaxRetry) })),
	sentinel(harness.ErrConcurrency, placeRun, label(locales.JobsErrConcurrency)),
	sentinel(harness.ErrNoDataset, placeData, label(locales.DatasetsErrNotFound)),
	sentinel(harness.ErrEmptyDataset, placeData, label(locales.JobsErrEmptyDataset)),
	sentinel(harness.ErrNameColumn, placeData, label(locales.JobsErrNameColumn)),
	sentinel(harness.ErrDatasetChanged, placeData, label(locales.JobsErrDatasetChanged)),
	sentinel(harness.ErrNoAgent, placeAgent, label(locales.JobsErrNoAgent)),
	sentinel(harness.ErrDefinitionNotFound, placeAgent, label(locales.JobsErrAgentGone)),
	sentinel(harness.ErrNoGrantApps, placeAgent, label(locales.JobsErrNoGrantApps)),
	sentinel(harness.ErrApp, placeAgent, label(locales.JobsErrApp)),
	sentinel(errNoApps, placeAgent, label(locales.NeedsApproveNoApps)),
	sentinel(harness.ErrNotAPK, placePhones, label(locales.JobsErrNotAPK)),
	sentinel(harness.ErrNoTask, placeSteps, label(locales.JobsErrNoGoal)),

	// templates
	sentinel(harness.ErrTemplateName, placeStart, label(func() string { return locales.JobsErrTemplateName(harness.MaxTemplateName) })),
	sentinel(harness.ErrTemplateTaken, placeStart, label(locales.JobsErrTemplateTaken)),
	sentinel(harness.ErrTemplatesFull, placeStart, label(func() string { return locales.JobsErrTemplatesFull(harness.MaxTemplates) })),
	sentinel(harness.ErrNoTemplate, placeStart, label(locales.JobsErrNoTemplate)),

	// what the person does to a batch task
	sentinel(harness.ErrNoJob, placeStart, label(locales.JobsErrGone)),
	sentinel(harness.ErrJobState, placeStart, label(locales.JobsErrState)),
	sentinel(harness.ErrRowState, placeStart, label(locales.JobsErrRows)),
	sentinel(harness.ErrNoTranscript, placeStart, label(locales.JobsErrNoTranscript)),
}

// entryOf is the entry of the first error in the table that err matches.
func entryOf(err error) (errEntry, bool) {
	for _, e := range errorTable {
		if e.match(err) {
			return e, true
		}
	}
	return errEntry{}, false
}

// errorText says why something failed, in the app's words; "" for the
// person's own Cancel. An error the table does not know, such as the system's,
// is said as it is.
func (a *app) errorText(err error) string {
	if e, ok := entryOf(err); ok {
		return e.text(a, err)
	}
	return err.Error()
}
