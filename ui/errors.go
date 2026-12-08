package ui

import (
	"cmp"
	"context"
	"errors"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/history"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/secret"
)

// Why a dataset, a task, a template, a schedule or a group was refused, in
// the app's words. errorTable is the one place that maps the typed errors of
// internal/dataset, internal/operator, internal/schedule and the gateway's
// groups to their labels, and, for the form of a task, to the part of it they
// are about (errors_test.go fails for an exported error that is in neither
// the table nor its list of those shown elsewhere).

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

var errorTable = []errEntry{
	sentinel(secret.ErrCancelled, placeStart, silent),
	sentinel(context.Canceled, placeStart, silent),
	sentinel(operator.ErrNoModel, placeStart, silent),
	sentinel(operator.ErrTooLong, placeStart, label(locales.ComposerErrTooLong)),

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
	sentinel(dataset.ErrTooBig, placeData, label(func() string { return locales.DatasetsErrTooBig(dataset.MaxFileBytes >> 20) })),
	sentinel(dataset.ErrRowIDs, placeData, label(locales.DatasetsErrRowIDs)),
	typed(placeData, func(_ *app, e *dataset.CellValueError) string {
		return locales.DatasetsErrCellValue(e.Row, e.Column, kindLabel(e.Kind))
	}),
	sentinel(dataset.ErrCellValue, placeData, label(locales.DatasetsErrCellFits)),
	sentinel(dataset.ErrKey, placeData, label(locales.DatasetsErrKey)),
	sentinel(dataset.ErrStale, placeData, label(locales.DatasetsErrStale)),
	typed(placeData, func(_ *app, e *dataset.SecretIntoError) string { return locales.DatasetsErrSecretInto(e.Column) }),
	sentinel(dataset.ErrNoUndo, placeData, label(locales.DatasetsErrNoUndo)),

	// the form of a batch task
	sentinel(operator.ErrNoInstruction, placeSteps, label(locales.JobsErrNoInstruction)),
	sentinel(operator.ErrInstructionText, placeSteps, label(func() string { return locales.JobsErrInstructionText(operator.MaxInstruction) })),
	typed(placeSteps, func(_ *app, e *operator.UnknownVariableError) string { return locales.JobsErrUnknownVariable(e.Name) }),
	sentinel(operator.ErrTitle, placeTitle, label(func() string { return locales.JobsErrTitle(operator.MaxTitle) })),
	sentinel(operator.ErrNoPhones, placePhones, label(locales.JobsErrNoPhones)),
	sentinel(operator.ErrPhone, placePhones, label(locales.JobsErrPhoneGone)),
	sentinel(operator.ErrPhoneGone, placePhones, label(locales.JobsErrPhoneGone)),
	sentinel(operator.ErrBusy, placePhones, label(locales.JobsErrBusy)),
	typed(placePhones, func(a *app, e *operator.NotAndroidError) string {
		return locales.JobsErrNotAndroid(cmp.Or(e.Name, a.phoneName(e.Device)))
	}),
	sentinel(operator.ErrLimits, placeRun, label(locales.JobsErrLimit)),
	sentinel(operator.ErrRetry, placeRun, label(func() string { return locales.JobsErrRetry(operator.MaxRetry) })),
	sentinel(operator.ErrConcurrency, placeRun, label(locales.JobsErrConcurrency)),
	sentinel(operator.ErrNoDataset, placeData, label(locales.DatasetsErrNotFound)),
	sentinel(operator.ErrEmptyDataset, placeData, label(locales.JobsErrEmptyDataset)),
	sentinel(operator.ErrNameColumn, placeData, label(locales.JobsErrNameColumn)),
	sentinel(operator.ErrDatasetChanged, placeData, label(locales.JobsErrDatasetChanged)),
	sentinel(operator.ErrNoAgent, placeAgent, label(locales.JobsErrNoAgent)),
	sentinel(operator.ErrDefinitionNotFound, placeAgent, label(locales.JobsErrAgentGone)),
	sentinel(operator.ErrNoGrantApps, placeAgent, label(locales.JobsErrNoGrantApps)),
	sentinel(operator.ErrApp, placeAgent, label(locales.JobsErrApp)),
	sentinel(errNoApps, placeAgent, label(locales.NeedsApproveNoApps)),
	sentinel(operator.ErrNotAPK, placePhones, label(locales.JobsErrNotAPK)),
	sentinel(operator.ErrNoTask, placeSteps, label(locales.JobsErrNoTask)),
	sentinel(operator.ErrSource, placeData, label(locales.JobsErrSource)),
	sentinel(operator.ErrNoSource, placeData, label(locales.JobsErrNoSource)),
	sentinel(operator.ErrSourceAsk, placeData, label(locales.JobsErrNoSource)),
	sentinel(operator.ErrPhoneColumn, placeData, label(locales.JobsErrPhoneColumn)),
	sentinel(operator.ErrNoGroups, placePhones, label(locales.JobsErrNoGroups)),
	sentinel(operator.ErrTooManyOutputs, placeData, label(func() string { return locales.JobsErrTooManyOutputs(operator.MaxOutputs) })),
	typed(placeData, func(_ *app, e *operator.OutputTakenError) string { return locales.JobsErrOutputTaken(e.Name) }),
	sentinel(operator.ErrOutputName, placeData, label(func() string { return locales.JobsErrOutputName(operator.MaxFieldName) })),
	sentinel(operator.ErrOutputType, placeData, label(locales.JobsErrOutputType)),
	sentinel(operator.ErrWait, placeRun, label(locales.JobsErrWait)),
	sentinel(operator.ErrNotSchedulable, placeStart, label(locales.JobsErrNotSchedulable)),

	// templates
	sentinel(operator.ErrTemplateName, placeStart, label(func() string { return locales.JobsErrTemplateName(operator.MaxTemplateName) })),
	sentinel(operator.ErrTemplateTaken, placeStart, label(locales.JobsErrTemplateTaken)),
	sentinel(operator.ErrTemplatesFull, placeStart, label(func() string { return locales.JobsErrTemplatesFull(operator.MaxTemplates) })),
	sentinel(operator.ErrNoTemplate, placeStart, label(locales.JobsErrNoTemplate)),

	// what the person does to a batch task
	sentinel(operator.ErrNoJob, placeStart, label(locales.JobsErrGone)),
	sentinel(operator.ErrJobState, placeStart, label(locales.JobsErrState)),
	sentinel(operator.ErrRowState, placeStart, label(locales.JobsErrRows)),
	sentinel(operator.ErrNoTranscript, placeStart, label(locales.JobsErrNoTranscript)),
	sentinel(operator.ErrNotInJob, placeStart, label(locales.JobsErrNotInJob)),
	sentinel(operator.ErrProposal, placeStart, label(locales.JobsErrProposal)),
	typed(placeStart, func(_ *app, e *operator.ColumnTakenError) string {
		return locales.JobsErrColumnTaken(joinList(e.Columns))
	}),
	typed(placeStart, func(_ *app, e *operator.FieldValueError) string {
		kind := locales.DatasetsKindNumber()
		if e.Type == operator.FieldBool {
			kind = locales.DatasetsKindBool()
		}
		return locales.JobsErrFieldValue(e.Field, kind)
	}),
	typed(placeStart, func(_ *app, e *operator.DatasetInUseError) string { return locales.JobsErrDatasetInUse(e.Title) }),

	// template schedules
	sentinel(schedule.ErrNoTarget, placePhones, label(locales.JobsErrNoPhones)),
	sentinel(schedule.ErrWait, placeRun, label(locales.JobsErrWait)),

	// groups and tags of phones
	sentinel(gateway.ErrGroupName, placeStart, label(func() string { return locales.GroupsErrName(history.MaxGroupName) })),
	sentinel(gateway.ErrGroupTaken, placeStart, label(locales.GroupsErrTaken)),
	sentinel(gateway.ErrTooManyGroups, placeStart, label(func() string { return locales.GroupsErrFull(history.MaxGroups) })),
	sentinel(gateway.ErrUnknownGroup, placePhones, label(locales.GroupsErrGone)),
	sentinel(gateway.ErrTag, placeStart, label(func() string { return locales.GroupsErrTag(history.MaxTag) })),
	sentinel(gateway.ErrTooManyTags, placeStart, label(func() string { return locales.GroupsErrTooManyTags(history.MaxTags) })),
	sentinel(gateway.ErrNoHistory, placeStart, label(locales.GroupsErrNoHistory)),
	sentinel(gateway.ErrUnknownDevice, placePhones, label(locales.JobsErrPhoneGone)),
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
