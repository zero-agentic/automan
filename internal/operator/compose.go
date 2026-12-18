// Send task's form (docs/notes/fleet-tasks.md, D2) as plain data, and the
// job it describes.

package operator

import (
	"slices"
	"strconv"
	"strings"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// Compose is Send task's form: what the person typed and chose, for the
// phones of Target.
type Compose struct {
	Text   string     `json:"text,omitempty"`
	FlowID string     `json:"flow_id,omitempty"`
	Flow   *spec.Flow `json:"flow,omitempty"`
	Title  string     `json:"title,omitempty"`
	Dist   Dist       `json:"dist"`
	Target Target     `json:"target"`
	// Data, NameColumn, Assign and PhoneColumn go with DistRows only;
	// PhoneColumn with AssignColumn only.
	Data        Source `json:"data"`
	NameColumn  string `json:"name_column,omitempty"`
	Assign      Assign `json:"assign,omitempty"`
	PhoneColumn string `json:"phone_column,omitempty"`

	Outputs []OutputField `json:"outputs,omitempty"`
	Trial   bool          `json:"trial,omitempty"`
	// Once is how many phones work at once, as typed; "" is every phone.
	Once   string `json:"once,omitempty"`
	Retry  int    `json:"retry,omitempty"`
	PerRow Limits `json:"per_row"`
	// Total is the whole job's cost limit, as typed; "" is none.
	Total string      `json:"total,omitempty"`
	Agent string      `json:"agent,omitempty"`
	Mode  policy.Mode `json:"mode,omitempty"`
	// AppsOnly limits the rows to Apps, of which it needs one.
	AppsOnly      bool         `json:"apps_only,omitempty"`
	Apps          []string     `json:"apps,omitempty"`
	Install       *InstallSpec `json:"install,omitempty"`
	ClearAfterRow bool         `json:"clear_after_row,omitempty"`
}

// ComposeSpec is the job c describes. It fails on what only the form
// knows: a total that is no number (ErrLimits), apps only with none
// (ErrNoApps); StartJob checks the rest.
func ComposeSpec(c Compose) (JobSpec, error) {
	s := JobSpec{Title: strings.TrimSpace(c.Title), Dist: c.Dist, Target: Target{Phones: slices.Clone(c.Target.Phones), Group: c.Target.Group},
		Outputs: slices.Clone(c.Outputs), Trial: c.Trial, Concurrency: onceOf(c.Once), Retry: c.Retry, Agent: c.Agent, Mode: c.Mode,
		PerRow: c.PerRow, ClearAfterRow: c.ClearAfterRow}
	if text := strings.TrimSpace(c.Text); text != "" {
		s.Instructions = []Instruction{{Text: text}}
	}
	s.FlowID = strings.TrimSpace(c.FlowID)
	if c.Flow != nil {
		cp := c.Flow.Clone()
		s.Flow = &cp
	}
	if c.Install != nil {
		in := *c.Install
		s.Install = &in
	}
	if c.Dist == DistRows {
		s.Assign, s.NameColumn = c.Assign, c.NameColumn
		if s.Assign == AssignColumn {
			s.PhoneColumn = c.PhoneColumn
		}
		s.Source = c.Data
		s.Source.Columns = slices.Clone(c.Data.Columns)
		s.Source.Rows = nil
		for _, row := range c.Data.Rows {
			s.Source.Rows = append(s.Source.Rows, slices.Clone(row))
		}
	}
	if t := strings.TrimSpace(c.Total); t != "" {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return s, ErrLimits
		}
		s.Total = v
	}
	if c.AppsOnly {
		if s.Apps = slices.Clone(c.Apps); len(s.Apps) == 0 {
			return s, ErrNoApps
		}
	}
	return s, nil
}

// ComposeOf is the form that describes s, false when the form cannot hold
// it: a flow, an install, clearing an app's data, rows pasted into the
// job, or rows that name their phones.
func ComposeOf(s JobSpec) (Compose, bool) {
	if s.Flow != nil || s.FlowID != "" || s.Install != nil || s.ClearAfterRow || s.Assign == AssignColumn ||
		s.Source.Kind != SourceNone && s.Source.Kind != SourceDataset {
		return Compose{}, false
	}
	c := Compose{Text: s.Current().Text, Title: s.Title, Dist: s.Dist, Target: Target{Phones: slices.Clone(s.Target.Phones), Group: s.Target.Group},
		Outputs: slices.Clone(s.Outputs), Trial: s.Trial, Retry: s.Retry, PerRow: s.PerRow, Agent: s.Agent, Mode: s.Mode,
		AppsOnly: len(s.Apps) > 0, Apps: slices.Clone(s.Apps)}
	if s.Dist == DistRows {
		c.Data, c.NameColumn, c.Assign = Source{Kind: s.Source.Kind, Dataset: s.Source.Dataset}, s.NameColumn, s.Assign
	}
	if s.Concurrency > 0 {
		c.Once = strconv.Itoa(s.Concurrency)
	}
	if s.Total > 0 {
		c.Total = strconv.FormatFloat(s.Total, 'f', -1, 64)
	}
	return c, true
}

// onceOf is how many phones work at once, as typed: 0 is every phone.
func onceOf(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
