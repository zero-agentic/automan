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
	"github.com/zero-agentic/automan/internal/secret"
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
	ErrDist            = errors.New("harness: a job is split every phone, by data or by the planner")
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
	ErrNoDataset       = errors.New("harness: the job's dataset is gone")
	ErrEmptyDataset    = errors.New("harness: the job's data has no rows")
	ErrNameColumn      = errors.New("harness: the column that names a row is not in the data")
	ErrUnknownVariable = errors.New("harness: the instruction uses a variable that is no column")
	ErrClearNeedsFile  = errors.New("harness: clearing an app's data after each row needs the file that installs the app")
	ErrTooManyOutputs  = fmt.Errorf("harness: a job has at most %d output fields", MaxOutputs)
	ErrOutputName      = fmt.Errorf("harness: an output field's name is 1 to %d characters, unique, with no {{ or }}", MaxFieldName)
	ErrOutputType      = errors.New("harness: an output field is text, number, yes/no or image")
	ErrWait            = errors.New("harness: an unattended job holds a row from a minute to a day")
	// ErrNotSchedulable: a job that types secrets or installs an app needs
	// the person's authorization, which nobody gives an unattended run.
	ErrNotSchedulable = errors.New("harness: a job with secret columns or an install cannot run unattended")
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
	// DistPlan: the orchestrator proposes tasks, and runs them once the
	// person confirms (orch.go).
	DistPlan Dist = "plan"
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
	Instructions []Instruction `json:"instructions"`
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

// Heading is the job's title: the one the person gave, else the first line
// of its instruction.
func (s JobSpec) Heading() string {
	if t := strings.TrimSpace(s.Title); t != "" {
		return t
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
	case DistEach, DistRows, DistPlan:
	default:
		return ErrDist
	}
	if len(s.Instructions) == 0 {
		return ErrNoInstruction
	}
	for _, in := range s.Instructions {
		if err := checkInstruction(in.Text); err != nil {
			return err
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
		return ErrNoSource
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
	// Columns and Rows are the data's text columns and their cells, and
	// RowIDs the dataset's ids of the rows (none for other data).
	Columns []string
	Rows    [][]string
	RowIDs  []string
	// Secrets are the dataset's secret columns, by name; their cells are
	// sealed and no row holds them.
	Secrets []string
	// Updated is when the dataset was last saved, and Locked says its secret
	// columns' key is gone.
	Updated time.Time
	Locked  bool
}

// Resolve checks the spec and returns what the job runs over, as the data is
// now: the job keeps its own copy. A job split every phone has a row for each
// phone and no columns. The instruction may use a secret column: it stands
// for the column the row types.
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
	if s.Dist == DistRows && len(out.Rows) == 0 {
		return Resolved{}, ErrEmptyDataset
	}
	if s.NameColumn != "" && s.NameColumn != NameRowNumber && !slices.Contains(out.Columns, s.NameColumn) {
		return Resolved{}, fmt.Errorf("%w: %q", ErrNameColumn, s.NameColumn)
	}
	if s.Assign == AssignColumn && !slices.Contains(out.Columns, s.PhoneColumn) {
		return Resolved{}, fmt.Errorf("%w: %q", ErrPhoneColumn, s.PhoneColumn)
	}
	if s.Dist != DistPlan {
		for _, in := range s.Instructions {
			for _, m := range variable.FindAllStringSubmatch(in.Text, -1) {
				name := strings.TrimSpace(m[1])
				if !slices.Contains(out.Columns, name) && !slices.Contains(out.Secrets, name) {
					return Resolved{}, &UnknownVariableError{Name: name}
				}
			}
		}
	}
	for _, f := range s.Outputs {
		if slices.ContainsFunc(out.Secrets, func(c string) bool { return strings.EqualFold(c, f.Name) }) {
			return Resolved{}, &OutputTakenError{Name: f.Name}
		}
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
	out.Updated, out.Locked = t.Updated, t.Locked
	cols := map[string]dataset.Column{}
	// A secret column is not the job's text: its cells are sealed.
	var keep []int
	for i, c := range t.Columns {
		cols[c.Name] = c
		if c.Kind == dataset.KindSecret {
			out.Secrets = append(out.Secrets, c.Name)
			continue
		}
		keep = append(keep, i)
		out.Columns = append(out.Columns, c.Name)
	}
	out.Rows = make([][]string, len(t.Cells))
	for r, row := range t.Cells {
		out.Rows[r] = make([]string, len(keep))
		for k, i := range keep {
			out.Rows[r][k] = row[i]
		}
	}
	out.RowIDs = slices.Clone(t.RowIDs)
	return cols, nil
}

// resolveJob reads the rows of an ended job into out: its columns, then its
// outputs, from the latest attempt of each row. Its secret columns are
// columns whose cells are the lock and the name, with no value.
func (r *Runner) resolveJob(id string, out *Resolved) error {
	j, ok := r.Job(id)
	switch {
	case !ok:
		return ErrNoJob
	case j.State.Live() || j.State == JobProposed || j.State == JobInterrupted:
		return ErrJobState
	case j.Planned():
		// Its tasks are no rows of data.
		return ErrSource
	}
	out.Columns = slices.Clone(j.Columns)
	for _, c := range j.Secrets {
		out.Columns = append(out.Columns, c)
	}
	for _, f := range j.Spec.Outputs {
		if !slices.Contains(out.Columns, f.Name) {
			out.Columns = append(out.Columns, f.Name)
		}
	}
	for i, s := range j.latestSubs() {
		row := make([]string, len(out.Columns))
		copy(row, j.Rows[i])
		for k, c := range j.Secrets {
			row[len(j.Columns)+k] = secret.Mask(c)
		}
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

// secretsUsed are the secret columns the instructions use, in the dataset's
// order.
func (s JobSpec) secretsUsed(secrets []string) []string {
	var out []string
	for _, c := range secrets {
		if slices.ContainsFunc(s.Instructions, func(in Instruction) bool {
			return slices.ContainsFunc(variable.FindAllStringSubmatch(in.Text, -1), func(m []string) bool { return strings.TrimSpace(m[1]) == c })
		}) {
			out = append(out, c)
		}
	}
	return out
}

// variable matches {{column}} in an instruction.
var variable = regexp.MustCompile(`\{\{([^{}\n]*)\}\}`)

// expand is a row's words: the instruction with each {{column}} replaced by
// the row's value, and each secret column by its mask, the lock and the
// column's name, which the row types. A value goes in once and is not read
// again, so one that holds {{x}} stays as it is. It is the person's data, not
// their words: tags in it that could end the task's wrapper are made harmless
// (defang) and a long one is cut at dataset.MaxCell characters.
func expand(text string, columns, cells, secrets []string) (string, error) {
	unknown, missing := "", false
	out := variable.ReplaceAllStringFunc(strings.TrimSpace(text), func(m string) string {
		name := strings.TrimSpace(m[2 : len(m)-2])
		if slices.Contains(secrets, name) {
			return secret.Mask(name)
		}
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
