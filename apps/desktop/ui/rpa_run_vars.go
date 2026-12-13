// The run panel's variables: where each of the flow's {{variables}} takes
// its value, a column of the run's dataset or a value typed for it.

package ui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
)

// rpaRunVar is where a variable takes its value: column, a column of the
// run's dataset, unless fixed, the value typed for it.
type rpaRunVar struct {
	name   string
	fixed  *mg.Signal[bool]
	column *mg.Signal[string]
	value  *mg.Signal[string]
}

// rpaRunVars are the sources of names, the variables of a run.
func rpaRunVars(names []string) []rpaRunVar {
	out := make([]rpaRunVar, len(names))
	for i, n := range names {
		out[i] = rpaRunVar{name: n, fixed: mg.NewSignal(true), column: mg.NewSignal(""), value: mg.NewSignal("")}
	}
	return out
}

// rpaDatasetFor is the first dataset with a column of each name, or "".
func rpaDatasetFor(names []string, list []dataset.Info) string {
	for _, d := range list {
		if !slices.ContainsFunc(names, func(n string) bool { return !rpaHasColumn(d.Columns, n) }) {
			return d.ID
		}
	}
	return ""
}

func rpaHasColumn(cols []dataset.Column, name string) bool {
	return slices.ContainsFunc(cols, func(c dataset.Column) bool { return c.Name == name })
}

// pick makes each variable take the column of its name in cols, when
// there is one, else the value typed for it.
func (v rpaRunVar) pick(cols []dataset.Column) {
	has := rpaHasColumn(cols, v.name)
	v.fixed.Set(!has)
	v.column.Set("")
	if has {
		v.column.Set(v.name)
	}
}

// ok reports whether v has a value from the dataset of cols.
func (v rpaRunVar) ok(cols []dataset.Column) bool {
	if v.fixed.Get() {
		return strings.TrimSpace(v.value.Get()) != ""
	}
	return rpaHasColumn(cols, v.column.Get())
}

// source is v as the job takes it.
func (v rpaRunVar) source() operator.FlowVar {
	if v.fixed.Peek() {
		return operator.FlowVar{Value: v.value.Peek()}
	}
	return operator.FlowVar{Column: v.column.Peek()}
}

// rpaRunVarsSection is a row for each variable of st's flow: its name,
// whether it takes a column or a value, and which.
func (a *app) rpaRunVarsSection(st *rpaRunPanelState) {
	if len(st.vars) == 0 {
		return
	}
	cols := func() []dataset.Column {
		id := st.datasetID.Get()
		for _, d := range a.datasets.Get().List {
			if d.ID == id {
				return d.Columns
			}
		}
		return nil
	}
	mg.Column().Style(s.Gap(sp2)).Children(func() {
		sectionLabel(locales.RpaRunVars())
		for _, v := range st.vars {
			mg.Column().Style(s.Gap(6)).Children(func() {
				mg.Row().Style(s.Align(s.Center), s.Gap(sp2), s.MinHeight(26)).Children(func() {
					mg.Text(v.name).Style(rpaVarChip, s.SingleLine(true))
					mg.Spacer()
					mg.Show(func() bool { return st.datasetID.Get() != "" }, func() {
						seg := func() int {
							if v.fixed.Get() {
								return 1
							}
							return 0
						}
						idx := mg.NewSignal(mg.Untrack(seg))
						mg.Watch(seg, func(i, _ int) { idx.Set(i) })
						mg.Watch(idx.Get, func(i, _ int) { v.fixed.Set(i == 1) })
						rpaSegmented(idx, v.name, []string{locales.RpaRunVarColumn(), locales.RpaRunVarValue()}).Style(s.Width(180))
					})
				})
				mg.Show(func() bool { return v.fixed.Get() || st.datasetID.Get() == "" }, func() {
					in := mg.TextInput(v.value).Placeholder(locales.RpaRunVarValue())
					in.Label(v.name)
					in.Style(rpaInput, s.When(func() bool { return strings.TrimSpace(v.value.Get()) == "" }, rpaInputBad))
				})
				mg.Show(func() bool { return !v.fixed.Get() && st.datasetID.Get() != "" }, func() {
					mg.Dynamic(func() {
						names := []string{""}
						for _, c := range cols() {
							names = append(names, c.Name)
						}
						choiceSelect(v.name, names, func(n string) string { return nonEmpty(n, locales.RpaRunVarNoColumn()) }, v.column.Get, v.column.Set).
							Style(rpaSelect, s.When(func() bool { return !rpaHasColumn(cols(), v.column.Get()) }, rpaInputBad))
					})
				})
			})
		}
	})
	// The dataset chosen, or its columns as they come, gives each variable
	// the column of its name.
	key := func() string {
		var b strings.Builder
		b.WriteString(st.datasetID.Get())
		for _, c := range cols() {
			b.WriteString("\x00" + c.Name)
		}
		return b.String()
	}
	mg.Watch(key, func(string, string) {
		c := mg.Untrack(cols)
		for _, v := range st.vars {
			v.pick(c)
		}
	})
}

var rpaVarChip = s.Of(s.Padding(1, 8), s.Radius(rSmall), s.Background(pal.accentTint), s.TextColor(pal.accentInk),
	s.FontSize(fsSmall), s.FontWeight(fwMedium), s.MinWidth(0))
