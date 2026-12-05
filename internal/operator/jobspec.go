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
	MaxSpecSteps = 20
	MaxStepText  = 2000 // characters
	MaxRetry     = 3
	MaxTitle     = 120 // characters
)

// Errors of a job's spec.
var (
	ErrNoSteps         = errors.New("harness: a job needs a step")
	ErrTooManySteps    = fmt.Errorf("harness: a job has at most %d steps", MaxSpecSteps)
	ErrStepText        = fmt.Errorf("harness: a step is 1 to %d characters", MaxStepText)
	ErrTitle           = fmt.Errorf("harness: a title is at most %d characters on one line", MaxTitle)
	ErrNoPhones        = errors.New("harness: a job needs a phone")
	ErrPhone           = errors.New("harness: a phone is named twice or not at all")
	ErrAssign          = errors.New("harness: assign is queue or round robin")
	ErrRetry           = fmt.Errorf("harness: retry is 0 to %d", MaxRetry)
	ErrConcurrency     = errors.New("harness: more phones at once than the job has")
	ErrLimits          = errors.New("harness: a limit is not a number of at least 0")
	ErrApp             = errors.New("harness: an app is named by its id")
	ErrNoDataset       = errors.New("harness: the job's dataset is gone")
	ErrEmptyDataset    = errors.New("harness: the job's dataset has no rows")
	ErrNameColumn      = errors.New("harness: the column that names a row is not in the dataset")
	ErrUnknownVariable = errors.New("harness: a step uses a variable that is no column")
	ErrClearNeedsFile  = errors.New("harness: clearing an app's data after each row needs the file that installs the app")
)

// UnknownVariableError is a {{variable}} that is no column of the dataset; it
// matches ErrUnknownVariable.
type UnknownVariableError struct{ Name string }

func (e *UnknownVariableError) Error() string { return ErrUnknownVariable.Error() + ": " + e.Name }

func (e *UnknownVariableError) Is(target error) bool { return target == ErrUnknownVariable }

// Assign is how a job hands its rows to its phones.
type Assign string

const (
	// AssignQueue: a free phone takes the next row.
	AssignQueue Assign = "queue"
	// AssignRoundRobin: row i runs on phone (i-1) mod N, for data that belongs
	// to a phone.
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

// JobSpec is what the person fills in to start a batch task, and what a
// template keeps.
type JobSpec struct {
	// Title is the job's name; empty is the first line of Steps (Heading).
	Title string `json:"title,omitempty"`
	// Steps are the person's words, one step each, up to MaxSpecSteps. A
	// {{column}} in a step is replaced by the row's value (expand).
	Steps []string `json:"steps"`
	// Dataset is a dataset's id; empty is one row per phone and no variables.
	Dataset string `json:"dataset,omitempty"`
	// NameColumn is the column whose value names a row, in Activity, in cards
	// and in notifications: empty is the first column, NameRowNumber is
	// "Row N". Without a dataset a row is named after its phone.
	NameColumn  string   `json:"name_column,omitempty"`
	Phones      []string `json:"phones"` // device ids
	Assign      Assign   `json:"assign,omitempty"`
	Concurrency int      `json:"concurrency,omitempty"` // phones working at once; 0 is all of them
	Retry       int      `json:"retry,omitempty"`       // more attempts for a row that fails, 0 to MaxRetry
	Agent       string   `json:"agent,omitempty"`       // a definition; empty is operator
	Apps        []string `json:"apps,omitempty"`        // phone_connect's app list
	// Mode is the permission mode of every task of the job, which the
	// person chooses on its form; "" follows Automan's or the default.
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
}

// Heading is the job's title: the one the person gave, else the first line
// of its first step.
func (s JobSpec) Heading() string {
	if t := strings.TrimSpace(s.Title); t != "" {
		return t
	}
	if len(s.Steps) == 0 {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(s.Steps[0]), "\n")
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

// Check reports why the spec cannot start a job, before the dataset, the
// phones or the model are looked at.
func (s JobSpec) Check() error { return s.check(true) }

// check is Check; a template may leave its phones for the person to pick when
// it starts, so it passes needPhones false.
func (s JobSpec) check(needPhones bool) error {
	switch {
	case len(s.Steps) == 0:
		return ErrNoSteps
	case len(s.Steps) > MaxSpecSteps:
		return ErrTooManySteps
	}
	for _, step := range s.Steps {
		if n := utf8.RuneCountInString(strings.TrimSpace(step)); n == 0 || n > MaxStepText {
			return ErrStepText
		}
	}
	return s.checkRun(needPhones)
}

// checkRun is check without the steps: the title, the phones, how rows are
// handed out and the limits, which a job with a goal has too.
func (s JobSpec) checkRun(needPhones bool) error {
	if n := utf8.RuneCountInString(s.Title); n > MaxTitle || strings.ContainsFunc(s.Title, unicode.IsControl) {
		return ErrTitle
	}
	if needPhones && len(s.Phones) == 0 {
		return ErrNoPhones
	}
	for i, p := range s.Phones {
		if p == "" || slices.Contains(s.Phones[:i], p) {
			return ErrPhone
		}
	}
	switch s.Assign {
	case "", AssignQueue, AssignRoundRobin:
	default:
		return ErrAssign
	}
	if s.Mode != "" && !s.Mode.Valid() {
		return ErrBadMode
	}
	switch {
	case s.Retry < 0 || s.Retry > MaxRetry:
		return ErrRetry
	case s.Concurrency < 0 || len(s.Phones) > 0 && s.Concurrency > len(s.Phones):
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
	return nil
}

// Resolved is what a spec runs over, as its dataset is now.
type Resolved struct {
	// Columns and Rows are the dataset's text columns and their cells.
	Columns []string
	Rows    [][]string
	// Secrets are the dataset's secret columns, by name; their cells are
	// sealed and no row holds them.
	Secrets []string
	// Updated is when the dataset was last saved, and Locked says its secret
	// columns' key is gone.
	Updated time.Time
	Locked  bool
}

// Resolve checks the spec and returns the rows the job runs over, as the
// dataset is now: the job keeps its own copy. Without a dataset there is one
// row per phone and no columns, and a step may use no variable. A step may use
// a secret column: it stands for the column the row types.
func (s JobSpec) Resolve(store *dataset.Store) (Resolved, error) {
	if err := s.Check(); err != nil {
		return Resolved{}, err
	}
	var out Resolved
	if s.Dataset == "" {
		out.Rows = make([][]string, len(s.Phones))
		for i := range out.Rows {
			out.Rows[i] = []string{}
		}
	} else {
		t, err := store.Get(s.Dataset)
		switch {
		case errors.Is(err, dataset.ErrNotFound):
			return Resolved{}, ErrNoDataset
		case err != nil:
			return Resolved{}, err
		case len(t.Cells) == 0:
			return Resolved{}, ErrEmptyDataset
		}
		out.Updated, out.Locked = t.Updated, t.Locked
		// A secret column is not the job's text: its cells are sealed.
		var keep []int
		for i, c := range t.Columns {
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
	}
	if s.NameColumn != "" && s.NameColumn != NameRowNumber && !slices.Contains(out.Columns, s.NameColumn) {
		return Resolved{}, fmt.Errorf("%w: %q", ErrNameColumn, s.NameColumn)
	}
	for _, step := range s.Steps {
		for _, m := range variable.FindAllStringSubmatch(step, -1) {
			name := strings.TrimSpace(m[1])
			if !slices.Contains(out.Columns, name) && !slices.Contains(out.Secrets, name) {
				return Resolved{}, &UnknownVariableError{Name: name}
			}
		}
	}
	return out, nil
}

// secretsUsed are the secret columns the steps use, in the dataset's order.
func (s JobSpec) secretsUsed(secrets []string) []string {
	var out []string
	for _, c := range secrets {
		if slices.ContainsFunc(s.Steps, func(step string) bool {
			return slices.ContainsFunc(variable.FindAllStringSubmatch(step, -1), func(m []string) bool { return strings.TrimSpace(m[1]) == c })
		}) {
			out = append(out, c)
		}
	}
	return out
}

// variable matches {{column}} in a step.
var variable = regexp.MustCompile(`\{\{([^{}\n]*)\}\}`)

// expand is a row's words: the steps, numbered, with each {{column}} replaced
// by the row's value, and each secret column by its mask, the lock and the
// column's name, which the row types. A value goes in once and is not read
// again, so one that holds {{x}} stays as it is. It is the person's data, not
// their words: tags in it that could end the task's wrapper are made harmless
// (defang) and a long one is cut at dataset.MaxCell characters.
func expand(steps, columns, cells, secrets []string) (string, error) {
	var b strings.Builder
	unknown, missing := "", false
	for i, step := range steps {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%d. ", i+1)
		b.WriteString(variable.ReplaceAllStringFunc(strings.TrimSpace(step), func(m string) string {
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
		}))
	}
	if missing {
		return "", &UnknownVariableError{Name: unknown}
	}
	return b.String(), nil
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
// phone's name when the job has no dataset.
func (s JobSpec) rowName(columns, cells []string, n int, phone string) string {
	if s.Dataset == "" {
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
