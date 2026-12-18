package operator

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

// Limits of a job's spec.
const (
	MaxInstruction = 8000 // characters
	MaxRetry       = 3
	MaxTitle       = 120 // characters
	MaxOutputs     = 20
	MaxFieldName   = 40   // characters
	MaxValueText   = 2000 // characters of a text value
	// MinWait and MaxWait bound how long an unattended job holds a row that
	// needs the person.
	MinWait     = time.Minute
	MaxWait     = 24 * time.Hour
	DefaultWait = 30 * time.Minute
)

// Errors of a job's spec.
var (
	ErrNoInstruction   = errors.New("harness: a job needs an instruction")
	ErrInstructionText = fmt.Errorf("harness: an instruction is 1 to %d characters", MaxInstruction)
	ErrTitle           = fmt.Errorf("harness: a title is at most %d characters on one line", MaxTitle)
	ErrNoPhones        = errors.New("harness: a job needs a phone")
	ErrPhone           = errors.New("harness: a phone is named twice or not at all")
	ErrDist            = errors.New("harness: a job is split every phone or by data")
	ErrSource          = errors.New("harness: the job's data is not one it can run over")
	ErrNoSource        = errors.New("harness: a job split by data needs data")
	ErrSourceAsk       = errors.New("harness: the job asks for its data when it starts")
	ErrNoGroups        = errors.New("harness: groups of phones are not supported here")
	ErrAssign          = errors.New("harness: assign is queue, column or round robin")
	ErrPhoneColumn     = errors.New("harness: the column that names a row's phone is not in the data")
	ErrRetry           = fmt.Errorf("harness: retry is 0 to %d", MaxRetry)
	ErrConcurrency     = errors.New("harness: more phones at once than the job has")
	ErrLimits          = errors.New("harness: a limit is not a number of at least 0")
	ErrApp             = errors.New("harness: an app is named by its id")
	ErrNoApps          = errors.New("harness: a job limited to apps names none")
	ErrNoDataset       = errors.New("harness: the job's dataset is gone")
	ErrDatasetChanged  = errors.New("harness: the job's dataset changed after the job started")
	ErrEmptyDataset    = errors.New("harness: the job's data has no rows")
	ErrNameColumn      = errors.New("harness: the column that names a row is not in the data")
	ErrUnknownVariable = errors.New("harness: the instruction uses a variable that is no column")
	ErrClearNeedsFile  = errors.New("harness: clearing an app's data after each row needs the file that installs the app")
	ErrTooManyOutputs  = fmt.Errorf("harness: a job has at most %d output fields", MaxOutputs)
	ErrOutputName      = fmt.Errorf("harness: an output field's name is 1 to %d characters, unique, with no {{ or }}", MaxFieldName)
	ErrOutputType      = errors.New("harness: an output field is text, number, yes/no or image")
	ErrWait            = errors.New("harness: an unattended job holds a row from a minute to a day")
	// ErrNotSchedulable: a job that installs an app needs the person's
	// authorization, which nobody gives an unattended run.
	ErrNotSchedulable = errors.New("harness: a job with an install cannot run unattended")
	ErrFlow           = errors.New("harness: invalid flow")
	ErrNoFlow         = errors.New("harness: no such flow")
)

// UnknownVariableError is a {{variable}} that is no column of the data; it
// matches ErrUnknownVariable.
type UnknownVariableError struct{ Name string }

func (e *UnknownVariableError) Error() string { return ErrUnknownVariable.Error() + ": " + e.Name }

func (e *UnknownVariableError) Is(target error) bool { return target == ErrUnknownVariable }

// FieldValueError: AcceptRow was given, or would keep, a value of a number
// or yes/no field that is text which is neither.
type FieldValueError struct {
	Field string
	Type  FieldType
}

func (e *FieldValueError) Error() string {
	return "harness: the value of " + e.Field + " is no " + string(e.Type)
}

// OutputTakenError is an output field named like a column of the data that
// no field of its type wrote back; it matches ErrOutputName.
type OutputTakenError struct{ Name string }

func (e *OutputTakenError) Error() string {
	return "harness: an output field is named like a column of the data: " + e.Name
}

func (e *OutputTakenError) Is(target error) bool { return target == ErrOutputName }

// Dist is how a job splits its work over its phones.
type Dist string

const (
	// DistEach: one row on every phone, with no data.
	DistEach Dist = "each"
	// DistRows: a row for each row of the data; free phones take them.
	DistRows Dist = "rows"
)

// SourceKind is where a job's rows come from.
type SourceKind string

const (
	SourceNone    SourceKind = ""
	SourceRows    SourceKind = "rows"    // pasted text or a file, kept with the job
	SourceDataset SourceKind = "dataset" // one of the person's datasets
	SourceJob     SourceKind = "job"     // the rows and outputs of an ended job
	SourceAsk     SourceKind = "ask"     // a template's: the run asks for the data
)

// Source is the data a job runs over.
type Source struct {
	Kind    SourceKind `json:"kind,omitempty"`
	Dataset string     `json:"dataset,omitempty"`
	Job     string     `json:"job,omitempty"`
	// Columns and Rows are the pasted data of SourceRows. A job moves them
	// into its rows file; a template keeps them.
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
}

// Target are the phones a job runs on.
type Target struct {
	Phones []string `json:"phones,omitempty"` // device ids
	// Group is a group of phones, resolved to Phones when the job starts
	// (Options.ResolveGroup).
	Group string `json:"group,omitempty"`
}

// Unattended is set for a job nobody watches: a schedule started it.
type Unattended struct {
	// Wait is how long a row that needs the person is held for their
	// answer; 0 is DefaultWait.
	Wait time.Duration `json:"wait,omitempty"`
	// Notify tells the person of each held row.
	Notify bool `json:"notify,omitempty"`
}

// wait is how long a row is held.
func (u *Unattended) wait() time.Duration {
	if u == nil || u.Wait == 0 {
		return DefaultWait
	}
	return u.Wait
}

// Instruction is a version of a job's words.
type Instruction struct {
	Version int `json:"version"`
	// Text has {{column}} variables.
	Text string    `json:"text"`
	At   time.Time `json:"at,omitzero"`
	// Rerun: this version ran the ended rows again too (EditInstruction).
	Rerun bool `json:"rerun,omitempty"`
}

// FieldType is what an output field holds.
type FieldType string

const (
	FieldText   FieldType = "text"
	FieldNumber FieldType = "number"
	FieldBool   FieldType = "bool"
	FieldImage  FieldType = "image"
)

// OutputField is a value each row brings back, which the model gives in
// finish.
type OutputField struct {
	Name string    `json:"name"`
	Type FieldType `json:"type"`
}

// Value is an output field's value for a row.
type Value struct {
	// Text is a text value, or the raw text of an unsure number or bool.
	Text   string   `json:"text,omitempty"`
	Number *float64 `json:"number,omitempty"`
	Bool   *bool    `json:"bool,omitempty"`
	// File is an image value: a file the row saved, as a path in the
	// phone's folder (jobs/<job>/row-<n>/<name>).
	File string `json:"file,omitempty"`
	// Unsure: the model doubts it, or it did not parse.
	Unsure bool `json:"unsure,omitempty"`
}

// Cell is the value as a dataset's cell holds it.
func (v Value) Cell() string {
	switch {
	case v.Number != nil:
		return dataset.FormatNumber(*v.Number)
	case v.Bool != nil:
		return dataset.FormatBool(*v.Bool)
	case v.File != "":
		return v.File
	}
	return v.Text
}

// Assign is how a job hands its rows to its phones.
type Assign string

const (
	// AssignQueue: a free phone takes the next row.
	AssignQueue Assign = "queue"
	// AssignColumn: a row goes to the phone its PhoneColumn names, by name
	// or id.
	AssignColumn Assign = "column"
	// AssignRoundRobin: row i runs on phone (i-1) mod N, fixed as the job
	// starts, for data that belongs to a phone.
	AssignRoundRobin Assign = "round_robin"
)

// NameRowNumber is JobSpec.NameColumn for rows named "Row N". It is no
// column's name: a column name has no {{.
const NameRowNumber = "{{row}}"

// Limits bound what a job's row, or the job, may use; 0 is no limit set,
// and a row then runs with Ask Automan's.
type Limits struct {
	Steps   int     `json:"steps,omitempty"`
	Minutes int     `json:"minutes,omitempty"`
	Cost    float64 `json:"cost,omitempty"` // US dollars
}

// JobSpec is what the person fills in to send a task to phones, and what a
// template keeps.
type JobSpec struct {
	// Title is the job's name; empty is the first line of the instruction.
	Title string `json:"title,omitempty"`
	Dist  Dist   `json:"dist"`
	// Instructions are the versions of the job's words, the last current.
	// A {{column}} in one is replaced by the row's value (expand).
	// Optional when FlowID or Flow is set.
	Instructions []Instruction `json:"instructions,omitempty"`
	// FlowID references a saved flow in ~/.automan/rpa/<id>.yaml;
	// Flow holds the immutable execution snapshot captured when the job
	// starts (Decision W1), or an inline flow.
	FlowID string     `json:"flow_id,omitempty"`
	Flow   *spec.Flow `json:"flow,omitempty"`
	// Vars give the flow's {{variables}} their values on every row, by
	// name; a variable without one takes the column of its name.
	Vars map[string]FlowVar `json:"vars,omitempty"`
	// Outputs are the values each row brings back.
	Outputs []OutputField `json:"outputs,omitempty"`
	Source  Source        `json:"source"`
	// NameColumn is the column whose value names a row, in Activity, in cards
	// and in notifications: empty is the first column, NameRowNumber is
	// "Row N". A row of DistEach is named after its phone.
	NameColumn string `json:"name_column,omitempty"`
	Target     Target `json:"target"`
	Assign     Assign `json:"assign,omitempty"`
	// PhoneColumn is the column that names a row's phone (AssignColumn).
	PhoneColumn string `json:"phone_column,omitempty"`
	// Concurrency is how many phones work at once, 1 to the job's phones; 0
	// is all of them.
	Concurrency int `json:"concurrency,omitempty"`
	// Retry is how many more attempts a row gets after a system error, 0 to
	// MaxRetry.
	Retry int `json:"retry,omitempty"`
	// Trial runs one row on one phone, then waits for ContinueJob.
	Trial bool     `json:"trial,omitempty"`
	Agent string   `json:"agent,omitempty"` // a definition; empty is operator
	Apps  []string `json:"apps,omitempty"`  // phone_connect's app list
	// Mode is the permission mode of the rows, which the person chooses on
	// its form; "" follows Automan's or the default. SetJobMode changes it
	// for the rows that start after.
	Mode   policy.Mode `json:"mode,omitempty"`
	PerRow Limits      `json:"per_row"`
	// Total is the most the whole job may cost, in US dollars; 0 is none. The
	// form pre-fills SuggestedTotal.
	Total float64 `json:"total,omitempty"`
	// Install is the file that goes on each phone before its first row, and
	// ClearAfterRow clears that app's data after every row. Both need the
	// person's authorization (PlanJob).
	Install       *InstallSpec `json:"install,omitempty"`
	ClearAfterRow bool         `json:"clear_after_row,omitempty"`
	// Unattended is set by a schedule's run; nil is the person's own.
	Unattended *Unattended `json:"unattended,omitempty"`
}

// FlowVar is where a flow's variable takes its value: Column, a column of
// the job's data, or else Value, the same on every row.
type FlowVar struct {
	Column string `json:"column,omitempty"`
	Value  string `json:"value,omitempty"`
}

// flowVars are the values of the flow's variables on a row of columns and
// cells: the row's own, with those Vars gives.
func (s JobSpec) flowVars(columns, cells []string) map[string]string {
	vars := rowVars(columns, cells)
	for name, v := range s.Vars {
		if v.Column == "" {
			vars[name] = v.Value
		} else if i := slices.Index(columns, v.Column); i >= 0 && i < len(cells) {
			vars[name] = cells[i]
		}
	}
	return vars
}

// Current is the instruction rows run with now.
func (s JobSpec) Current() Instruction {
	if len(s.Instructions) == 0 {
		return Instruction{}
	}
	return s.Instructions[len(s.Instructions)-1]
}

// instruction is the text of a version, the current one when there is none.
func (s JobSpec) instruction(version int) string {
	for _, in := range s.Instructions {
		if in.Version == version {
			return in.Text
		}
	}
	return s.Current().Text
}

// Heading is the job's title: the one the person gave, else the flow's
// name, else the first line of its instruction.
func (s JobSpec) Heading() string {
	if t := strings.TrimSpace(s.Title); t != "" {
		return t
	}
	if s.Flow != nil && strings.TrimSpace(s.Flow.Name) != "" {
		return oneLine(s.Flow.Name)
	}
	if s.FlowID != "" {
		return oneLine(s.FlowID)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(s.Current().Text), "\n")
	return oneLine(first)
}

// RowConfig is the Config a row runs with: base, the model and limits of Ask
// Automan, with the job's definition and the limits the job sets over them.
func (s JobSpec) RowConfig(base Config) Config {
	base.Agent = s.Agent
	return applyLimits(base, s.PerRow)
}

// applyLimits is cfg with the limits l sets.
func applyLimits(cfg Config, l Limits) Config {
	if l.Steps > 0 {
		cfg.MaxSteps = l.Steps
	}
	if l.Minutes > 0 {
		cfg.MaxTime = time.Duration(l.Minutes) * time.Minute
	}
	if l.Cost > 0 {
		cfg.MaxCost = l.Cost
	}
	return cfg
}

// SuggestedTotal is what the form pre-fills as the job's total: the cost
// limit of a row times the number of rows, so that the person sees what the
// job may cost.
func (s JobSpec) SuggestedTotal(base Config, rows int) float64 {
	return s.RowConfig(base).Normalize().MaxCost * float64(rows)
}

// Check reports why the spec cannot start a job, before the data, the
// phones or the model are looked at.
func (s JobSpec) Check() error { return s.check(false) }

// check is Check; a template may leave its target and its data for the
// person to give when it starts (template true).
func (s JobSpec) check(template bool) error {
	switch s.Dist {
	case DistEach, DistRows:
	default:
		return ErrDist
	}
	if len(s.Instructions) == 0 && s.Flow == nil && strings.TrimSpace(s.FlowID) == "" {
		return ErrNoInstruction
	}
	for _, in := range s.Instructions {
		if err := checkInstruction(in.Text); err != nil {
			return err
		}
	}
	if s.Flow != nil {
		if errs := lint.Errors(lint.Lint(*s.Flow, lint.Options{})); len(errs) > 0 {
			return fmt.Errorf("%w: %s", ErrFlow, errs[0].Message)
		}
	}
	if n := utf8.RuneCountInString(s.Title); n > MaxTitle || strings.ContainsFunc(s.Title, unicode.IsControl) {
		return ErrTitle
	}
	if !template && len(s.Target.Phones) == 0 && s.Target.Group == "" {
		return ErrNoPhones
	}
	for i, p := range s.Target.Phones {
		if p == "" || slices.Contains(s.Target.Phones[:i], p) {
			return ErrPhone
		}
	}
	if err := s.checkSource(template); err != nil {
		return err
	}
	switch s.Assign {
	case "", AssignQueue, AssignRoundRobin:
	case AssignColumn:
		if s.PhoneColumn == "" {
			return ErrPhoneColumn
		}
	default:
		return ErrAssign
	}
	if err := checkOutputs(s.Outputs); err != nil {
		return err
	}
	if s.Mode != "" && !s.Mode.Valid() {
		return ErrBadMode
	}
	switch {
	case s.Retry < 0 || s.Retry > MaxRetry:
		return ErrRetry
	case s.Concurrency < 0 || len(s.Target.Phones) > 0 && s.Target.Group == "" && s.Concurrency > len(s.Target.Phones):
		return ErrConcurrency
	}
	for _, v := range []float64{s.Total, s.PerRow.Cost} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return ErrLimits
		}
	}
	if s.PerRow.Steps < 0 || s.PerRow.Minutes < 0 {
		return ErrLimits
	}
	if s.ClearAfterRow && s.Install == nil {
		return ErrClearNeedsFile
	}
	for _, app := range s.Apps {
		if strings.TrimSpace(app) == "" {
			return ErrApp
		}
	}
	if u := s.Unattended; u != nil {
		if u.Wait != 0 && (u.Wait < MinWait || u.Wait > MaxWait) {
			return ErrWait
		}
		if s.Install != nil || s.ClearAfterRow {
			return ErrNotSchedulable
		}
	}
	return nil
}

// checkInstruction refuses an empty or too long instruction.
func checkInstruction(text string) error {
	if n := utf8.RuneCountInString(strings.TrimSpace(text)); n == 0 || n > MaxInstruction {
		return ErrInstructionText
	}
	return nil
}

// checkSource refuses data the job's split cannot use.
func (s JobSpec) checkSource(template bool) error {
	src := s.Source
	switch {
	case s.Dist != DistRows && src.Kind != SourceNone:
		return ErrSource
	case s.Dist == DistRows && src.Kind == SourceNone:
		if s.Flow == nil && strings.TrimSpace(s.FlowID) == "" {
			return ErrNoSource
		}
	}
	switch src.Kind {
	case SourceNone:
	case SourceAsk:
		if !template {
			return ErrSourceAsk
		}
	case SourceRows:
		if len(src.Columns) == 0 || len(src.Columns) > dataset.MaxColumns || len(src.Rows) > dataset.MaxRows {
			return ErrSource
		}
		for i, c := range src.Columns {
			if c == "" || utf8.RuneCountInString(c) > dataset.MaxColumnName || strings.Contains(c, "{{") || strings.Contains(c, "}}") || slices.Contains(src.Columns[:i], c) {
				return ErrSource
			}
		}
		for _, row := range src.Rows {
			if len(row) > len(src.Columns) {
				return ErrSource
			}
			for _, cell := range row {
				if utf8.RuneCountInString(cell) > dataset.MaxCell {
					return ErrSource
				}
			}
		}
	case SourceDataset:
		if src.Dataset == "" {
			return ErrSource
		}
	case SourceJob:
		if src.Job == "" {
			return ErrSource
		}
	default:
		return ErrSource
	}
	return nil
}

// checkOutputs refuses fields with no name, a name twice, or no type.
func checkOutputs(fields []OutputField) error {
	if len(fields) > MaxOutputs {
		return ErrTooManyOutputs
	}
	for i, f := range fields {
		n := utf8.RuneCountInString(f.Name)
		if n == 0 || n > MaxFieldName || f.Name != strings.TrimSpace(f.Name) || strings.Contains(f.Name, "{{") || strings.Contains(f.Name, "}}") ||
			strings.ContainsFunc(f.Name, unicode.IsControl) || slices.ContainsFunc(fields[:i], func(o OutputField) bool { return strings.EqualFold(o.Name, f.Name) }) {
			return ErrOutputName
		}
		switch f.Type {
		case FieldText, FieldNumber, FieldBool, FieldImage:
		default:
			return ErrOutputType
		}
	}
	return nil
}

// Resolved is what a spec runs over, as its data and phones are now.
type Resolved struct {
	// Phones are the target's phones, the group's members included.
	Phones []string
	// Columns and Rows are the data's columns and their cells, and RowIDs
	// the dataset's ids of the rows (none for other data).
	Columns []string
	Rows    [][]string
	RowIDs  []string
	// Updated is when the dataset was last saved.
	Updated time.Time
	// Flow is the resolved, snapshotted flow when the job runs a
	// flow (Decision W1).
	Flow *spec.Flow
}

// Resolve checks the spec and returns what the job runs over, as the data is
// now: the job keeps its own copy. A job split every phone has a row for each
// phone and no columns.
func (r *Runner) Resolve(s JobSpec) (Resolved, error) {
	if err := s.Check(); err != nil {
		return Resolved{}, err
	}
	var out Resolved
	phones, err := r.targetPhones(s.Target)
	if err != nil {
		return Resolved{}, err
	}
	out.Phones = phones
	if s.Concurrency > len(phones) {
		return Resolved{}, ErrConcurrency
	}
	var sourced map[string]dataset.Column
	switch s.Source.Kind {
	case SourceNone:
		if s.Dist == DistEach {
			out.Rows = make([][]string, len(phones))
			for i := range out.Rows {
				out.Rows[i] = []string{}
			}
		}
	case SourceRows:
		out.Columns = slices.Clone(s.Source.Columns)
		for _, row := range s.Source.Rows {
			cells := make([]string, len(out.Columns))
			copy(cells, row)
			out.Rows = append(out.Rows, cells)
		}
	case SourceDataset:
		if sourced, err = r.resolveDataset(s.Source.Dataset, &out); err != nil {
			return Resolved{}, err
		}
	case SourceJob:
		if err := r.resolveJob(s.Source.Job, &out); err != nil {
			return Resolved{}, err
		}
	}
	if s.Flow != nil {
		cp := s.Flow.Clone()
		out.Flow = &cp
	} else if id := strings.TrimSpace(s.FlowID); id != "" {
		if r.opt.RPA == nil {
			return Resolved{}, ErrNoFlow
		}
		loaded, err := r.opt.RPA.Get(id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return Resolved{}, fmt.Errorf("%w: %s", ErrNoFlow, id)
			}
			return Resolved{}, fmt.Errorf("%w: %v", ErrFlow, err)
		}
		out.Flow = &loaded
	}
	var stepCols map[string][]string
	if out.Flow != nil {
		stepTables, colsByStep, err := r.resolveStepDatasets(*out.Flow)
		if err != nil {
			return Resolved{}, err
		}
		stepCols = colsByStep
		// When running DistRows with no global dataset, derive row count and
		// display labels from the steps' bound datasets.
		if s.Dist == DistRows && s.Source.Kind == SourceNone {
			if len(stepTables) == 0 {
				return Resolved{}, ErrNoSource
			}
			rowCount, primary := stepDatasetRowCount(out.Flow.StepDatasets(), stepTables)
			if rowCount == 0 {
				return Resolved{}, ErrEmptyDataset
			}
			if len(primary.Columns) > 0 {
				out.Columns = []string{primary.Columns[0].Name}
			}
			out.Rows = make([][]string, rowCount)
			for i := range rowCount {
				if len(primary.Columns) > 0 && i < len(primary.Cells) && len(primary.Cells[i]) > 0 {
					out.Rows[i] = []string{primary.Cells[i][0]}
				} else {
					out.Rows[i] = []string{}
				}
			}
		} else if s.Dist == DistRows && len(stepTables) > 0 {
			for id, tbl := range stepTables {
				if len(tbl.Cells) > 1 && len(tbl.Cells) < len(out.Rows) {
					return Resolved{}, fmt.Errorf("%w: dataset %q has %d rows, need %d", ErrFlow, id, len(tbl.Cells), len(out.Rows))
				}
			}
		}
	}
	if s.Dist == DistRows && len(out.Rows) == 0 {
		return Resolved{}, ErrEmptyDataset
	}
	if s.NameColumn != "" && s.NameColumn != NameRowNumber && !slices.Contains(out.Columns, s.NameColumn) {
		return Resolved{}, fmt.Errorf("%w: %q", ErrNameColumn, s.NameColumn)
	}
	if s.Assign == AssignColumn && !slices.Contains(out.Columns, s.PhoneColumn) {
		return Resolved{}, fmt.Errorf("%w: %q", ErrPhoneColumn, s.PhoneColumn)
	}
	if out.Flow != nil {
		if errs := lint.Errors(lint.Lint(*out.Flow, lint.Options{Blocked: r.opt.Blocked})); len(errs) > 0 {
			return Resolved{}, fmt.Errorf("%w: %s", ErrFlow, errs[0].Message)
		}
		for _, name := range out.Flow.Vars(stepCols) {
			col := name
			if v, ok := s.Vars[name]; ok {
				if v.Column == "" {
					continue
				}
				col = v.Column
			}
			if !slices.Contains(out.Columns, col) {
				return Resolved{}, &UnknownVariableError{Name: name}
			}
		}
	}
	for _, in := range s.Instructions {
		for _, m := range variable.FindAllStringSubmatch(in.Text, -1) {
			name := strings.TrimSpace(m[1])
			if !slices.Contains(out.Columns, name) {
				return Resolved{}, &UnknownVariableError{Name: name}
			}
		}
	}
	for _, f := range s.Outputs {
		i := slices.IndexFunc(out.Columns, func(c string) bool { return strings.EqualFold(c, f.Name) })
		if i < 0 {
			continue
		}
		// A column this field wrote back may be refreshed by it.
		if c, ok := sourced[out.Columns[i]]; !ok || c.Source == nil || c.Kind != kindOf(f.Type) {
			return Resolved{}, &OutputTakenError{Name: f.Name}
		}
	}
	return out, nil
}

// targetPhones are the phones of a target: its own and its group's, in that
// order, each once.
func (r *Runner) targetPhones(t Target) ([]string, error) {
	phones := slices.Clone(t.Phones)
	if t.Group != "" {
		if r.opt.ResolveGroup == nil {
			return nil, ErrNoGroups
		}
		members, err := r.opt.ResolveGroup(t.Group)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			if !slices.Contains(phones, m) {
				phones = append(phones, m)
			}
		}
	}
	if len(phones) == 0 {
		return nil, ErrNoPhones
	}
	return phones, nil
}

// TargetOf is the phones a task goes to, as Send task and the job tools
// pick them: those selected (device ids), else the group the wall shows,
// else the idle phones.
func (r *Runner) TargetOf(sel []string, group string) Target {
	switch {
	case len(sel) > 0:
		return Target{Phones: slices.Clone(sel)}
	case group != "":
		return Target{Group: group}
	}
	var all []string
	if r.opt.Phones != nil {
		for _, d := range r.opt.Phones.Devices() {
			if !d.Paused {
				all = append(all, d.Info.ID)
			}
		}
	}
	views := r.phoneViews(all, "")
	var idle []string
	for _, id := range all {
		if views[id].ready {
			idle = append(idle, id)
		}
	}
	return Target{Phones: idle}
}

// resolveDataset reads the rows of a dataset into out, and returns its
// columns by name.
func (r *Runner) resolveDataset(id string, out *Resolved) (map[string]dataset.Column, error) {
	t, err := r.opt.Datasets.Get(id)
	switch {
	case errors.Is(err, dataset.ErrNotFound):
		return nil, ErrNoDataset
	case err != nil:
		return nil, err
	case len(t.Cells) == 0:
		return nil, ErrEmptyDataset
	}
	out.Updated = t.Updated
	cols := map[string]dataset.Column{}
	for _, c := range t.Columns {
		cols[c.Name] = c
		out.Columns = append(out.Columns, c.Name)
	}
	out.Rows = make([][]string, len(t.Cells))
	for r, row := range t.Cells {
		out.Rows[r] = slices.Clone(row)
	}
	out.RowIDs = slices.Clone(t.RowIDs)
	return cols, nil
}

// resolveStepDatasets loads every unique dataset bound on any step of spec,
// returning the tables by dataset ID and column names by step ID.
func (r *Runner) resolveStepDatasets(flow spec.Flow) (map[string]dataset.Table, map[string][]string, error) {
	dsIDs := flow.StepDatasets()
	if len(dsIDs) == 0 {
		return nil, nil, nil
	}
	if r.opt.Datasets == nil {
		return nil, nil, ErrNoDataset
	}
	tables := make(map[string]dataset.Table, len(dsIDs))
	colNames := make(map[string][]string, len(dsIDs))
	for _, id := range dsIDs {
		t, err := r.opt.Datasets.Get(id)
		switch {
		case errors.Is(err, dataset.ErrNotFound):
			return nil, nil, fmt.Errorf("%w: %s", ErrNoDataset, id)
		case err != nil:
			return nil, nil, err
		case len(t.Cells) == 0:
			return nil, nil, fmt.Errorf("%w: %s", ErrEmptyDataset, id)
		}
		tables[id] = t
		cols := make([]string, len(t.Columns))
		for i, c := range t.Columns {
			cols[i] = c.Name
		}
		colNames[id] = cols
	}
	byStep := map[string][]string{}
	record := func(steps []spec.Step) {
		for _, st := range steps {
			if id := strings.TrimSpace(st.Dataset); id != "" {
				byStep[st.ID] = colNames[id]
			}
		}
	}
	record(flow.Steps)
	record(flow.Teardown)
	return tables, byStep, nil
}

// stepDatasetRowCount returns the aligned batch row count across bound step
// datasets: single-row tables repeat across every row, while multi-row tables
// align by row index up to the shortest multi-row table.
func stepDatasetRowCount(order []string, tables map[string]dataset.Table) (int, dataset.Table) {
	if len(order) == 0 {
		return 0, dataset.Table{}
	}
	primary := tables[order[0]]
	minMulti := 0
	for _, id := range order {
		t := tables[id]
		if len(t.Cells) > 1 {
			if minMulti == 0 || len(t.Cells) < minMulti {
				minMulti = len(t.Cells)
				primary = t
			}
		}
	}
	if minMulti > 0 {
		return minMulti, primary
	}
	return len(primary.Cells), primary
}

// resolveJob reads the rows of an ended job into out: its columns, then its
// outputs, from the latest attempt of each row.
func (r *Runner) resolveJob(id string, out *Resolved) error {
	j, ok := r.Job(id)
	switch {
	case !ok:
		return ErrNoJob
	case j.State.Live() || j.State == JobProposed || j.State == JobInterrupted:
		return ErrJobState
	}
	out.Columns = slices.Clone(j.Columns)
	for _, f := range j.Spec.Outputs {
		if !slices.Contains(out.Columns, f.Name) {
			out.Columns = append(out.Columns, f.Name)
		}
	}
	for i, s := range j.Latest() {
		row := make([]string, len(out.Columns))
		copy(row, j.Rows[i])
		for _, f := range j.Spec.Outputs {
			if v, ok := s.Values[f.Name]; ok && !v.Unsure {
				row[slices.Index(out.Columns, f.Name)] = v.Cell()
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return nil
}

// kindOf is the kind of dataset column an output field writes back as.
func kindOf(t FieldType) dataset.Kind {
	switch t {
	case FieldNumber:
		return dataset.KindNumber
	case FieldBool:
		return dataset.KindBool
	case FieldImage:
		return dataset.KindImage
	}
	return dataset.KindText
}

// variable matches {{column}} in an instruction.
var variable = regexp.MustCompile(`\{\{([^{}\n]*)\}\}`)

// expand is a row's words: the instruction with each {{column}} replaced by
// the row's value. A value goes in once and is not read again, so one that
// holds {{x}} stays as it is. It is the person's data, not their words: tags
// in it that could end the task's wrapper are made harmless (defang) and a
// long one is cut at dataset.MaxCell characters.
func expand(text string, columns, cells []string) (string, error) {
	unknown, missing := "", false
	out := variable.ReplaceAllStringFunc(strings.TrimSpace(text), func(m string) string {
		name := strings.TrimSpace(m[2 : len(m)-2])
		c := slices.Index(columns, name)
		if c < 0 || c >= len(cells) {
			if !missing {
				unknown, missing = name, true
			}
			return m
		}
		return cut(defang(cells[c], skillTags), dataset.MaxCell)
	})
	if missing {
		return "", &UnknownVariableError{Name: unknown}
	}
	return out, nil
}

// cut shortens s to n characters, ending with … when it cut.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// rowName is the name of row n (from 1) in Activity, cards and
// notifications: its value in the NameColumn, which is the first column when
// none is set; "Row N" when the person chose that, or the value is empty; the
// phone's name for a job split every phone.
func (s JobSpec) rowName(columns, cells []string, n int, phone string) string {
	if s.Dist == DistEach {
		return phone
	}
	col := 0
	switch s.NameColumn {
	case "":
	case NameRowNumber:
		col = -1
	default:
		col = slices.Index(columns, s.NameColumn)
	}
	if col >= 0 && col < len(cells) {
		if name := oneLine(cells[col]); name != "" {
			return name
		}
	}
	return fmt.Sprintf("Row %d", n)
}

// clone is s with lists of its own.
func (s JobSpec) clone() JobSpec {
	s.Instructions, s.Outputs, s.Apps = slices.Clone(s.Instructions), slices.Clone(s.Outputs), slices.Clone(s.Apps)
	s.Target.Phones = slices.Clone(s.Target.Phones)
	s.Source.Columns = slices.Clone(s.Source.Columns)
	if s.Source.Rows != nil {
		rows := make([][]string, len(s.Source.Rows))
		for i, row := range s.Source.Rows {
			rows[i] = slices.Clone(row)
		}
		s.Source.Rows = rows
	}
	if s.Flow != nil {
		cp := s.Flow.Clone()
		s.Flow = &cp
	}
	if s.Install != nil {
		i := *s.Install
		s.Install = &i
	}
	if s.Unattended != nil {
		u := *s.Unattended
		s.Unattended = &u
	}
	return s
}
