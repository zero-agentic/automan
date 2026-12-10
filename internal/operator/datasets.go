package operator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/policy"
)

// The datasets extension's tools: the person's tables as a conversation reads and
// changes them. A table never travels through the model in bulk: Go parses
// a file, or text the person pasted, by reference, and the model sees its
// columns and a sample, then names the mapping. Every change goes through
// the Store (read, change, save with the time it read), and one that is not
// a deletion or a file written can be undone on the Datasets page.

// The limits of the dataset tools.
const (
	maxReadRows  = 50  // rows dataset_read gives at once
	maxSentRows  = 200 // rows the model writes in one call
	sampleRows   = 10  // rows a preview shows
	maxCellShown = 200 // characters of a cell a preview or read shows
)

// kindNames are the column kinds as the tools name them.
var kindNames = map[string]dataset.Kind{"text": dataset.KindText, "number": dataset.KindNumber, "bool": dataset.KindBool, "image": dataset.KindImage}

// kindName is a kind as the tools name it.
func kindName(k dataset.Kind) string {
	if k == dataset.KindText {
		return "text"
	}
	return string(k)
}

func objectSchema(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		var req []any
		for _, r := range required {
			req = append(req, r)
		}
		s["required"] = req
	}
	return s
}

func stringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

var kindProp = map[string]any{"type": "string", "enum": []any{"text", "number", "bool", "image"},
	"description": "What the column holds: text, number, bool (yes or no), or image (a picture file, given by its path)."}

var datasetProp = stringProp("The dataset, by its id or its name.")

// sourceProps are what dataset_preview and dataset_import read.
var sourceProps = map[string]any{
	"source": stringProp("The file to read, by its path (CSV, TSV, JSON or xlsx, or plain text with rule), or \"message\" for the text of the person's last message."),
	"sheet":  stringProp("The sheet of an xlsx workbook; the first when left out."),
	"skip_rows": map[string]any{"type": "integer", "minimum": 0,
		"description": "Rows (lines of text) above the header to skip, such as a title."},
	"columns": map[string]any{"type": "array", "description": "The columns to keep, in order, each from a column of the source, with its name and kind. All of them, as text, when left out.",
		"items": objectSchema([]string{"from"}, map[string]any{
			"from": stringProp("The column of the source, by its name."),
			"name": stringProp("Its name in the dataset; the source's when left out."),
			"kind": kindProp,
		})},
	"rule": objectSchema([]string{"columns", "pattern"}, map[string]any{
		"columns": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The columns the pattern's groups fill, in order."},
		"pattern": stringProp("A regular expression (RE2) that matches a whole line of a row, with one group for each column."),
		"skip":    map[string]any{"type": "integer", "minimum": 0, "description": "Lines at the start that hold no row."},
	}),
	"into": stringProp("A dataset to merge or append the rows into, by its id or name."),
	"key":  stringProp("The column whose value finds a row of into to change; rows with a new value are added."),
}

// datasetsExtension registers the dataset tools.
func (s *stretch) datasetsExtension(api *extensions.API) {
	ro, notDestructive, destructive := readOnlyHints(), notDestructiveHints(), destructiveHints()
	importProps := map[string]any{
		"name": stringProp("The new dataset's name, for create; the file's name when left out."),
		"mode": map[string]any{"type": "string", "enum": []any{"create", "append", "merge", "replace"},
			"description": "create a new dataset (the default without into); append the rows to into; merge them into into by key; replace into's rows and columns."},
	}
	for k, v := range sourceProps {
		importProps[k] = v
	}
	defs := []extensions.ToolDefinition{
		{Name: datasetListName, Label: "dataset_list", Annotations: ro, PromptSnippet: "List the person's datasets",
			Description: "List the person's datasets: each one's name, id, columns with their kinds, row count and when it last changed.",
			Parameters:  objectSchema(nil, map[string]any{"query": stringProp("Only the datasets whose name has these words.")}),
			Execute:     s.datasetList},
		{Name: datasetReadName, Label: "dataset_read", Annotations: ro, PromptSnippet: "Read rows of a dataset",
			Description: fmt.Sprintf("Read rows of a dataset as a Markdown table with each row's id, at most %d rows at a time.", maxReadRows),
			Parameters: objectSchema([]string{"dataset"}, map[string]any{
				"dataset": datasetProp,
				"from":    map[string]any{"type": "integer", "minimum": 1, "description": "The first row, from 1."},
				"count":   map[string]any{"type": "integer", "minimum": 1, "maximum": maxReadRows, "description": "How many rows."},
				"columns": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these columns."},
			}),
			Execute: s.datasetRead},
		{Name: datasetPreviewName, Label: "dataset_preview", Annotations: ro, PromptSnippet: "Parse a table file or pasted text without saving it",
			PromptGuidelines: []string{"Use dataset_preview, not read, for a table file (CSV, TSV, JSON, xlsx), and show the person what would be saved before dataset_import"},
			Description: fmt.Sprintf("Parse a file (CSV, TSV, JSON, xlsx), or the text of the person's last message, on the computer, and save nothing. "+
				"Returns the columns found with the kinds they look like, %d sample rows, the lines a rule missed, and with into how many rows a merge would change and add. "+
				"For free text, give a rule: Automan applies it to every line.", sampleRows),
			Parameters: objectSchema([]string{"source"}, sourceProps),
			Execute:    s.datasetPreview},
		{Name: datasetImportName, Label: "dataset_import", Annotations: notDestructive, PromptSnippet: "Save a parsed table file as a dataset",
			PromptGuidelines: []string{"Use dataset_import only once the person saw the preview and said to save it"},
			Description:      "Parse a file or the person's last message as dataset_preview does, and save it: as a new dataset, or appended, merged or replacing the rows of into. Returns the counts.",
			Parameters:       objectSchema([]string{"source"}, importProps),
			Execute:          s.datasetImport},
		{Name: datasetCreateName, Label: "dataset_create", Annotations: notDestructive, PromptSnippet: "Make a dataset of rows you write",
			PromptGuidelines: []string{"Use dataset_create and dataset_update only for rows the person typed in the chat, never for a file's rows"},
			Description:      fmt.Sprintf("Make a new dataset from columns and rows you write, at most %d rows.", maxSentRows),
			Parameters: objectSchema([]string{"name", "columns"}, map[string]any{
				"name": stringProp("The dataset's name."),
				"columns": map[string]any{"type": "array", "minItems": 1, "items": objectSchema([]string{"name"}, map[string]any{
					"name": stringProp("The column's name."), "kind": kindProp})},
				"rows": map[string]any{"type": "array", "maxItems": maxSentRows, "description": "Each row's cells, in the columns' order.",
					"items": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
			}),
			Execute: s.datasetCreate},
		{Name: datasetUpdateName, Label: "dataset_update", Annotations: notDestructive, PromptSnippet: "Change or add rows of a dataset",
			Description: fmt.Sprintf("Change rows of a dataset by their id, or by key, and add the rows that have neither, at most %d rows. A cell of a column the dataset lacks adds the column.", maxSentRows),
			Parameters: objectSchema([]string{"dataset", "rows"}, map[string]any{
				"dataset": datasetProp,
				"rows": map[string]any{"type": "array", "minItems": 1, "maxItems": maxSentRows, "items": objectSchema([]string{"cells"}, map[string]any{
					"id":    stringProp("The row's id, from dataset_read."),
					"cells": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Cells by column name."},
				})},
				"key": stringProp("The column whose value finds the row to change, for rows without an id."),
			}),
			Execute: s.datasetUpdate},
		{Name: datasetColumnsName, Label: "dataset_columns", Annotations: notDestructive, PromptSnippet: "Add, rename, remove or retype columns of a dataset",
			Description: "Edit the columns of a dataset: rename, then remove, then add, then change kinds.",
			Parameters: objectSchema([]string{"dataset"}, map[string]any{
				"dataset": datasetProp,
				"add": map[string]any{"type": "array", "items": objectSchema([]string{"name"}, map[string]any{
					"name": stringProp("The new column's name."), "kind": kindProp,
					"at": map[string]any{"type": "integer", "minimum": 1, "description": "Its position, from 1; the end when left out."}})},
				"rename": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "New names by old name."},
				"remove": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Columns to remove, with their cells."},
				"kinds":  map[string]any{"type": "object", "additionalProperties": kindProp, "description": "New kinds by column name."},
			}),
			Execute: s.datasetColumns},
		{Name: datasetDeleteName, Label: "dataset_delete", Annotations: destructive, PromptSnippet: "Delete a dataset",
			Description: "Delete a dataset and its files. It cannot be undone.",
			Parameters:  objectSchema([]string{"dataset"}, map[string]any{"dataset": datasetProp}),
			Execute:     s.datasetDelete},
		{Name: datasetExportName, Label: "dataset_export", Annotations: destructive, PromptSnippet: "Write a dataset to a CSV or xlsx file",
			Description: "Write a dataset to a file, CSV or xlsx, overwriting a file of that name.",
			Parameters: objectSchema([]string{"dataset", "path"}, map[string]any{
				"dataset": datasetProp,
				"path":    stringProp("The file to write (relative or absolute)."),
				"format":  map[string]any{"type": "string", "enum": []any{"csv", "xlsx"}, "description": "The file's format; from its name when left out, else csv."},
			}),
			Execute: s.datasetExport},
	}
	for _, d := range defs {
		d.ExecutionMode = agent.Sequential
		api.RegisterTool(d)
	}
}

// datasetsModeSentence is what the dataset tools may do in mode m.
func datasetsModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "The dataset tools only read."
	case policy.ModeRules, policy.ModeAuto:
		return "Deleting a dataset or writing it to a file asks the person first."
	}
	return ""
}

// The annotations of the extensions' own tools.
func readOnlyHints() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(true)}
}
func notDestructiveHints() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(false), DestructiveHint: new(false)}
}
func destructiveHints() extensions.ToolAnnotations {
	return extensions.ToolAnnotations{ReadOnlyHint: new(false), DestructiveHint: new(true)}
}

// datasetFailed is a dataset tool's error result for err.
func datasetFailed(err error) agent.AgentToolResult {
	text := strings.TrimPrefix(strings.TrimPrefix(err.Error(), "dataset: "), "harness: ")
	var inUse *DatasetInUseError
	switch {
	case errors.As(err, &inUse):
		return fail("in_use", fmt.Sprintf("The batch task %q (%s) runs over the dataset, or waits to: change it once that task ends.", inUse.Title, inUse.Job))
	case errors.Is(err, dataset.ErrNotFound):
		return fail("not_found", "No such dataset. Call dataset_list.")
	case errors.Is(err, dataset.ErrStale):
		return fail("stale", "The dataset was saved since you read it. Read it again, then change it.")
	case errors.Is(err, dataset.ErrFull), errors.Is(err, dataset.ErrTooManyRows), errors.Is(err, dataset.ErrTooManyColumns),
		errors.Is(err, dataset.ErrCell), errors.Is(err, dataset.ErrTooBig):
		return fail("limit", text+".")
	}
	return fail("invalid_argument", text+".")
}

// tableOf is the dataset that arg names, by id or name, as it is now.
func (r *Runner) tableOf(arg string) (dataset.Table, error) {
	info, ok := r.tableNamed(arg)
	if !ok {
		return dataset.Table{}, dataset.ErrNotFound
	}
	return r.opt.Datasets.Get(info.ID)
}

func (s *stretch) datasetList(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	list, _ := s.ru.r.opt.Datasets.List()
	q := strings.ToLower(argString(args, "query"))
	var lines []string
	for _, in := range list {
		if q != "" && !strings.Contains(strings.ToLower(in.Name), q) {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %q · id %s · %d rows · columns: %s · changed %s", in.Name, in.ID, in.Rows, columnKinds(in.Columns),
			in.Updated.Local().Format("2006-01-02 15:04")))
	}
	if len(lines) == 0 {
		return agent.TextResult("No dataset matches."), nil
	}
	return agent.TextResult(fmt.Sprintf("Datasets (%d of %d):\n%s", len(lines), dataset.MaxDatasets, strings.Join(lines, "\n"))), nil
}

// columnKinds are columns with their kinds.
func columnKinds(cols []dataset.Column) string {
	var out []string
	for _, c := range cols {
		out = append(out, fmt.Sprintf("%s (%s)", c.Name, kindName(c.Kind)))
	}
	return strings.Join(out, ", ")
}

func (s *stretch) datasetRead(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	t, err := s.ru.r.tableOf(argString(args, "dataset"))
	if err != nil {
		return datasetFailed(err), nil
	}
	cols := make([]int, 0, len(t.Columns))
	if names := argStrings(args, "columns"); len(names) > 0 {
		for _, n := range names {
			c := columnIndex(t, n)
			if c < 0 {
				return fail("invalid_argument", fmt.Sprintf("No column %q. The columns: %s.", n, columnList(t.Columns))), nil
			}
			cols = append(cols, c)
		}
	} else {
		for c := range t.Columns {
			cols = append(cols, c)
		}
	}
	from := max(argInt(args, "from", 1), 1)
	count := min(max(argInt(args, "count", maxReadRows), 1), maxReadRows)
	if from > len(t.Cells) {
		return agent.TextResult(fmt.Sprintf("%q has %d rows: there is no row %d.", t.Name, len(t.Cells), from)), nil
	}
	to := min(from+count-1, len(t.Cells))
	text := markdownTable(t, cols, from-1, to, true)
	tr := tools.TruncateHead(text, tools.TruncationOptions{MaxLines: 1 << 30})
	out := fmt.Sprintf("%q: %d rows, columns: %s\n\n%s", t.Name, len(t.Cells), columnKinds(t.Columns), tr.Content)
	shown := to
	if tr.Truncated {
		shown = from - 1 + max(tr.OutputLines-2, 0)
		out += fmt.Sprintf("\n\n[Showing rows %d-%d of %d (%s limit). Use from=%d to continue.]", from, shown, len(t.Cells), tools.FormatSize(tools.DefaultMaxBytes), shown+1)
	} else if to < len(t.Cells) {
		out += fmt.Sprintf("\n\n[Showing rows %d-%d of %d. Use from=%d to continue.]", from, to, len(t.Cells), to+1)
	}
	return agent.TextResult(out), nil
}

// columnIndex is the column of that name, in any case, or -1.
func columnIndex(t dataset.Table, name string) int {
	if c := t.Index(name); c >= 0 {
		return c
	}
	return slices.IndexFunc(t.Columns, func(c dataset.Column) bool { return strings.EqualFold(c.Name, name) })
}

// markdownTable is rows [from, to) of t's columns cols as a Markdown table,
// with the rows' numbers and, when ids, their ids.
func markdownTable(t dataset.Table, cols []int, from, to int, ids bool) string {
	var b strings.Builder
	head, rule := []string{"#"}, []string{"---"}
	if ids {
		head, rule = append(head, "id"), append(rule, "---")
	}
	for _, c := range cols {
		head, rule = append(head, mdCell(t.Columns[c].Name)), append(rule, "---")
	}
	b.WriteString("| " + strings.Join(head, " | ") + " |\n| " + strings.Join(rule, " | ") + " |")
	for r := from; r < to; r++ {
		line := []string{fmt.Sprint(r + 1)}
		if ids {
			id := ""
			if r < len(t.RowIDs) {
				id = t.RowIDs[r]
			}
			line = append(line, id)
		}
		for _, c := range cols {
			line = append(line, mdCell(cut(t.Cells[r][c], maxCellShown)))
		}
		b.WriteString("\n| " + strings.Join(line, " | ") + " |")
	}
	return b.String()
}

// mdCell is a cell as a Markdown table holds it: on one line, its bars
// escaped.
func mdCell(s string) string {
	return strings.ReplaceAll(oneLineAll(s), "|", `\|`)
}

// parsed is a source as the dataset tools read it.
type parsed struct {
	table  dataset.Table
	sheets []string
	missed []int
	lines  int
	// guessed are the kinds the columns look like, before any mapping.
	guessed []dataset.Kind
}

// parse reads args' source as dataset_preview and dataset_import do: a file
// by its path, against cwd, or the person's last message; through a rule
// for free text; then the columns args map, with their kinds.
func (s *stretch) parse(args map[string]any, cwd string) (parsed, agent.AgentToolResult, bool) {
	var out parsed
	source := argString(args, "source")
	var data []byte
	name := ""
	if source == "message" {
		s.ru.mu.Lock()
		if n := len(s.ru.said); n > 0 {
			data = []byte(s.ru.said[n-1])
		}
		s.ru.mu.Unlock()
		if len(data) == 0 {
			return out, fail("invalid_argument", "The person's last message has no text."), false
		}
	} else {
		path, err := tools.ResolveReadPath(source, cwd)
		if err != nil {
			return out, fail("invalid_argument", err.Error()), false
		}
		fi, err := os.Stat(path)
		switch {
		case err != nil:
			return out, fail("not_found", fmt.Sprintf("No file %s.", path)), false
		case fi.IsDir():
			return out, fail("invalid_argument", fmt.Sprintf("%s is a folder.", path)), false
		case fi.Size() > dataset.MaxFileBytes:
			return out, fail("limit", fmt.Sprintf("%s has more than %d MB.", path, dataset.MaxFileBytes>>20)), false
		}
		if data, err = os.ReadFile(path); err != nil {
			return out, fail("invalid_argument", err.Error()), false
		}
		name = filepath.Base(path)
	}
	opts := dataset.ParseOptions{Sheet: argString(args, "sheet"), SkipRows: argInt(args, "skip_rows", 0)}
	if strings.EqualFold(filepath.Ext(name), ".xlsx") {
		out.sheets, _ = dataset.Sheets(data)
	}
	var t dataset.Table
	var err error
	if rule, ok := args["rule"].(map[string]any); ok {
		r := dataset.Rule{Columns: argStrings(rule, "columns"), Pattern: argString(rule, "pattern"), Skip: argInt(rule, "skip", 0)}
		text := string(data)
		out.lines = strings.Count(text, "\n") + 1
		csvText, missed, err := r.Apply(text)
		if err != nil {
			return out, fail("invalid_argument", strings.TrimPrefix(err.Error(), "dataset: ")+"."), false
		}
		out.missed = missed
		title := strings.TrimSuffix(name, filepath.Ext(name))
		if t, err = dataset.ParseText(title+".csv", []byte(csvText)); err != nil {
			return out, datasetFailed(err), false
		}
	} else if t, err = dataset.ParseWith(name, data, opts); err != nil {
		return out, datasetFailed(err), false
	}
	if t.Name == "" {
		t.Name = "Pasted"
	}
	for c := range t.Columns {
		out.guessed = append(out.guessed, guessKind(t, c))
	}
	mapping, _ := args["columns"].([]any)
	if len(mapping) > 0 {
		var m dataset.Table
		m.Name, m.RowIDs = t.Name, t.RowIDs
		m.Cells = make([][]string, len(t.Cells))
		for _, x := range mapping {
			col, _ := x.(map[string]any)
			from := argString(col, "from")
			c := columnIndex(t, from)
			if c < 0 {
				return out, fail("invalid_argument", fmt.Sprintf("The source has no column %q. Its columns: %s.", from, columnList(t.Columns))), false
			}
			to := argString(col, "name")
			if to == "" {
				to = t.Columns[c].Name
			}
			m.Columns = append(m.Columns, dataset.Column{Name: to})
			for r := range t.Cells {
				m.Cells[r] = append(m.Cells[r], t.Cells[r][c])
			}
			if k := argString(col, "kind"); k != "" && k != "image" {
				if m, err = m.SetKind(len(m.Columns)-1, kindNames[k]); err != nil {
					return out, datasetFailed(err), false
				}
			}
		}
		m.Rows = len(m.Cells)
		t = m
	}
	out.table = t
	return out, agent.AgentToolResult{}, true
}

// guessKind is the kind every filled cell of a column fits: number, bool or
// text.
func guessKind(t dataset.Table, c int) dataset.Kind {
	number, boolean, filled := true, true, false
	for _, row := range t.Cells {
		v := strings.TrimSpace(row[c])
		if v == "" {
			continue
		}
		filled = true
		if _, ok := dataset.ParseNumber(v); !ok {
			number = false
		}
		if _, ok := dataset.ParseBool(v); !ok {
			boolean = false
		}
	}
	switch {
	case !filled:
		return dataset.KindText
	case number:
		return dataset.KindNumber
	case boolean:
		return dataset.KindBool
	}
	return dataset.KindText
}

// mergeCounts are how many rows of into a merge of in by key changes, and
// how many it adds.
func mergeCounts(into, merged dataset.Table) (changed, added int) {
	before := map[string][]string{}
	for r, id := range into.RowIDs {
		before[id] = into.Cells[r]
	}
	for r, id := range merged.RowIDs {
		was, ok := before[id]
		switch {
		case !ok:
			added++
		case !slices.Equal(was, merged.Cells[r][:len(was)]) || slices.ContainsFunc(merged.Cells[r][len(was):], func(s string) bool { return s != "" }):
			changed++
		}
	}
	return changed, added
}

func (s *stretch) datasetPreview(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	p, failed, ok := s.parse(args, ec.Cwd())
	if !ok {
		return failed, nil
	}
	t := p.table
	var b strings.Builder
	fmt.Fprintf(&b, "%q: %d rows, %d columns.", t.Name, len(t.Cells), len(t.Columns))
	if len(p.sheets) > 1 {
		fmt.Fprintf(&b, " The workbook's sheets: %s.", strings.Join(p.sheets, ", "))
	}
	var guessed []string
	for c, col := range t.Columns {
		k := guessKind(t, c)
		if col.Kind != dataset.KindText {
			k = col.Kind
		}
		guessed = append(guessed, fmt.Sprintf("%s (%s)", col.Name, kindName(k)))
	}
	b.WriteString("\nColumns, with the kind they look like: " + strings.Join(guessed, ", "))
	cols := make([]int, len(t.Columns))
	for c := range cols {
		cols[c] = c
	}
	n := min(sampleRows, len(t.Cells))
	fmt.Fprintf(&b, "\n\nThe first %d rows:\n%s", n, markdownTable(t, cols, 0, n, false))
	if p.lines > 0 {
		missed := p.missed
		if len(missed) > 20 {
			missed = missed[:20]
		}
		var ls []string
		for _, l := range missed {
			ls = append(ls, fmt.Sprint(l))
		}
		if len(p.missed) == 0 {
			b.WriteString("\n\nEvery line fits the rule.")
		} else {
			fmt.Fprintf(&b, "\n\n%d lines do not fit the rule: %s", len(p.missed), strings.Join(ls, ", "))
		}
	}
	if into := argString(args, "into"); into != "" {
		cur, err := s.ru.r.tableOf(into)
		if err != nil {
			return datasetFailed(err), nil
		}
		key := argString(args, "key")
		merged, err := dataset.Merge(cur, t, key)
		if err != nil {
			return datasetFailed(err), nil
		}
		changed, added := mergeCounts(cur, merged)
		fmt.Fprintf(&b, "\n\nMerged into %q", cur.Name)
		if key != "" {
			fmt.Fprintf(&b, " by %s", key)
		}
		fmt.Fprintf(&b, ": %d rows would change and %d would be added.", changed, added)
	}
	b.WriteString("\n\nNothing was saved.")
	return agent.TextResult(b.String()), nil
}

func (s *stretch) datasetImport(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	p, failed, ok := s.parse(args, ec.Cwd())
	if !ok {
		return failed, nil
	}
	t := p.table
	into, mode := argString(args, "into"), argString(args, "mode")
	if mode == "" {
		mode = "create"
		if into != "" {
			mode = "merge"
		}
	}
	if mode == "create" {
		if name := argString(args, "name"); name != "" {
			t.Name = name
		}
		t.ID, t.Updated = "", time.Time{}
		info, err := r.opt.Datasets.Save(t)
		if err != nil {
			return datasetFailed(err), nil
		}
		return agent.TextResult(fmt.Sprintf("Created the dataset %q (id %s): %d rows, columns: %s.", info.Name, info.ID, info.Rows, columnKinds(info.Columns))), nil
	}
	if into == "" {
		return fail("invalid_argument", "into is required to "+mode+"."), nil
	}
	cur, err := r.tableOf(into)
	if err != nil {
		return datasetFailed(err), nil
	}
	if err := r.datasetFree(cur.ID, ""); err != nil {
		return datasetFailed(err), nil
	}
	var next dataset.Table
	switch mode {
	case "append":
		next, err = dataset.Merge(cur, t, "")
	case "merge":
		next, err = dataset.Merge(cur, t, argString(args, "key"))
	case "replace":
		next = t
		next.ID, next.Name, next.Updated = cur.ID, cur.Name, cur.Updated
	}
	if err != nil {
		return datasetFailed(err), nil
	}
	changed, added := mergeCounts(cur, next)
	info, err := r.opt.Datasets.SaveUndoable(next)
	if err != nil {
		return datasetFailed(err), nil
	}
	if mode == "replace" {
		return agent.TextResult(fmt.Sprintf("Replaced the rows of %q: it has %d rows, columns: %s. The person can undo it on the Datasets page.", info.Name, info.Rows, columnKinds(info.Columns))), nil
	}
	return agent.TextResult(fmt.Sprintf("Saved into %q: %d rows changed, %d added; it has %d rows. The person can undo it on the Datasets page.", info.Name, changed, added, info.Rows)), nil
}

func (s *stretch) datasetCreate(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	t := dataset.Table{Info: dataset.Info{Name: argString(args, "name")}}
	list, _ := args["columns"].([]any)
	var images []int
	for i, x := range list {
		col, _ := x.(map[string]any)
		k := kindNames[argString(col, "kind")]
		if k == dataset.KindImage {
			images = append(images, i)
		}
		t.Columns = append(t.Columns, dataset.Column{Name: argString(col, "name"), Kind: k})
	}
	rows, _ := args["rows"].([]any)
	for i, x := range rows {
		cells := make([]string, len(t.Columns))
		vals, _ := x.([]any)
		if len(vals) > len(cells) {
			return fail("invalid_argument", fmt.Sprintf("Row %d has %d cells; the dataset has %d columns.", i+1, len(vals), len(cells))), nil
		}
		for c, v := range vals {
			cells[c], _ = v.(string)
		}
		t.Cells = append(t.Cells, cells)
	}
	t.Rows = len(t.Cells)
	// Pictures are files: they join the dataset once it is there.
	paths := map[[2]int]string{}
	for _, c := range images {
		for row := range t.Cells {
			if v := strings.TrimSpace(t.Cells[row][c]); v != "" {
				paths[[2]int{row, c}], t.Cells[row][c] = v, ""
			}
		}
	}
	info, err := r.opt.Datasets.Save(t)
	if err != nil {
		return datasetFailed(err), nil
	}
	if len(paths) > 0 {
		t, err = r.opt.Datasets.Get(info.ID)
		if err == nil {
			t, err = s.addPictures(t, paths, ec.Cwd())
		}
		if err == nil {
			info, err = r.opt.Datasets.Save(t)
		}
		if err != nil {
			return datasetFailed(fmt.Errorf("the dataset %q was made, without its pictures: %w", info.Name, err)), nil
		}
	}
	return agent.TextResult(fmt.Sprintf("Created the dataset %q (id %s): %d rows, columns: %s.", info.Name, info.ID, info.Rows, columnKinds(info.Columns))), nil
}

// addPictures copies the files of image cells, by path against cwd, into the
// dataset's files, and names them in the cells.
func (s *stretch) addPictures(t dataset.Table, paths map[[2]int]string, cwd string) (dataset.Table, error) {
	for at, p := range paths {
		abs, err := tools.ResolveReadPath(p, cwd)
		if err != nil {
			return t, err
		}
		name, err := s.ru.r.opt.Datasets.AddFile(t.ID, abs)
		if err != nil {
			return t, err
		}
		if t, err = t.SetCell(at[0], at[1], name); err != nil {
			return t, err
		}
	}
	return t, nil
}

func (s *stretch) datasetUpdate(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	t, err := r.tableOf(argString(args, "dataset"))
	if err != nil {
		return datasetFailed(err), nil
	}
	if err := r.datasetFree(t.ID, ""); err != nil {
		return datasetFailed(err), nil
	}
	before := t
	rows, _ := args["rows"].([]any)
	at := map[string]int{}
	for i, id := range t.RowIDs {
		at[id] = i
	}
	column := func(name string) (int, error) {
		if c := columnIndex(t, name); c >= 0 {
			return c, nil
		}
		var err error
		t, err = t.InsertColumn(len(t.Columns), name)
		return len(t.Columns) - 1, err
	}
	paths := map[[2]int]string{}
	set := func(row int, cells map[string]any) error {
		for name, v := range cells {
			c, err := column(name)
			if err != nil {
				return err
			}
			val, _ := v.(string)
			if t.Columns[c].Kind == dataset.KindImage && strings.TrimSpace(val) != "" {
				paths[[2]int{row, c}] = val
				continue
			}
			if t, err = t.SetCell(row, c, val); err != nil {
				return err
			}
		}
		return nil
	}
	var rest dataset.Table
	for i, x := range rows {
		row, _ := x.(map[string]any)
		cells, _ := row["cells"].(map[string]any)
		if id := argString(row, "id"); id != "" {
			n, ok := at[id]
			if !ok {
				return fail("not_found", fmt.Sprintf("Row %d: the dataset has no row with id %s.", i+1, id)), nil
			}
			if err := set(n, cells); err != nil {
				return datasetFailed(err), nil
			}
			continue
		}
		line := make([]string, len(rest.Columns))
		for name, v := range cells {
			c := slices.IndexFunc(rest.Columns, func(col dataset.Column) bool { return strings.EqualFold(col.Name, name) })
			if c < 0 {
				rest.Columns = append(rest.Columns, dataset.Column{Name: name})
				for r := range rest.Cells {
					rest.Cells[r] = append(rest.Cells[r], "")
				}
				line = append(line, "")
				c = len(rest.Columns) - 1
			}
			line[c], _ = v.(string)
		}
		rest.Cells = append(rest.Cells, line)
	}
	if len(rest.Cells) > 0 {
		rest.Rows = len(rest.Cells)
		if t, err = dataset.Merge(t, rest, argString(args, "key")); err != nil {
			return datasetFailed(err), nil
		}
	}
	if len(paths) > 0 {
		if t, err = s.addPictures(t, paths, ec.Cwd()); err != nil {
			return datasetFailed(err), nil
		}
	}
	changed, added := mergeCounts(before, t)
	info, err := r.opt.Datasets.SaveUndoable(t)
	if err != nil {
		return datasetFailed(err), nil
	}
	return agent.TextResult(fmt.Sprintf("Saved %q: %d rows changed, %d added; it has %d rows. The person can undo it on the Datasets page.", info.Name, changed, added, info.Rows)), nil
}

func (s *stretch) datasetColumns(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	t, err := r.tableOf(argString(args, "dataset"))
	if err != nil {
		return datasetFailed(err), nil
	}
	if err := r.datasetFree(t.ID, ""); err != nil {
		return datasetFailed(err), nil
	}
	missing := func(name string) agent.AgentToolResult {
		return fail("invalid_argument", fmt.Sprintf("No column %q. The columns: %s.", name, columnList(t.Columns)))
	}
	rename, _ := args["rename"].(map[string]any)
	for old, v := range rename {
		c := columnIndex(t, old)
		if c < 0 {
			return missing(old), nil
		}
		name, _ := v.(string)
		if t, err = t.RenameColumn(c, name); err != nil {
			return datasetFailed(err), nil
		}
	}
	for _, name := range argStrings(args, "remove") {
		c := columnIndex(t, name)
		if c < 0 {
			return missing(name), nil
		}
		if t, err = t.DeleteColumn(c); err != nil {
			return datasetFailed(err), nil
		}
	}
	add, _ := args["add"].([]any)
	for _, x := range add {
		col, _ := x.(map[string]any)
		at := min(max(argInt(col, "at", len(t.Columns)+1), 1), len(t.Columns)+1) - 1
		if t, err = t.InsertColumn(at, argString(col, "name")); err == nil {
			t, err = t.SetKind(at, kindNames[argString(col, "kind")])
		}
		if err != nil {
			return datasetFailed(err), nil
		}
	}
	kinds, _ := args["kinds"].(map[string]any)
	for name, v := range kinds {
		c := columnIndex(t, name)
		if c < 0 {
			return missing(name), nil
		}
		k, _ := v.(string)
		if t, err = t.SetKind(c, kindNames[k]); err != nil {
			return datasetFailed(err), nil
		}
	}
	info, err := r.opt.Datasets.SaveUndoable(t)
	if err != nil {
		return datasetFailed(err), nil
	}
	return agent.TextResult(fmt.Sprintf("Saved %q: columns %s. The person can undo it on the Datasets page.", info.Name, columnKinds(info.Columns))), nil
}

func (s *stretch) datasetDelete(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	info, ok := r.tableNamed(argString(args, "dataset"))
	if !ok {
		return datasetFailed(dataset.ErrNotFound), nil
	}
	if err := r.datasetFree(info.ID, ""); err != nil {
		return datasetFailed(err), nil
	}
	if err := r.opt.Datasets.Delete(info.ID); err != nil {
		return datasetFailed(err), nil
	}
	return agent.TextResult(fmt.Sprintf("Deleted the dataset %q.", info.Name)), nil
}

func (s *stretch) datasetExport(ctx context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	t, err := s.ru.r.tableOf(argString(args, "dataset"))
	if err != nil {
		return datasetFailed(err), nil
	}
	path, err := tools.ResolveToCwd(argString(args, "path"), ec.Cwd())
	if err != nil {
		return fail("invalid_argument", err.Error()), nil
	}
	format := argString(args, "format")
	if format == "" {
		format = "csv"
		if strings.EqualFold(filepath.Ext(path), ".xlsx") {
			format = "xlsx"
		}
	}
	var data []byte
	if format == "xlsx" {
		if data, err = t.XLSX(); err != nil {
			return fail("internal", err.Error()), nil
		}
	} else {
		data = t.CSV()
	}
	if _, err := tools.WithFileMutationQueue(path, func() (struct{}, error) {
		if ctx.Err() != nil {
			return struct{}{}, ctx.Err()
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, writeAtomic(path, data)
	}); err != nil {
		return fail("internal", err.Error()), nil
	}
	return agent.TextResult(fmt.Sprintf("Wrote %q (%d rows) to %s as %s.", t.Name, len(t.Cells), path, format)), nil
}

// writeAtomic writes data to path through a file beside it.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// tableNamed is the table with that id, or that name, which tables do not share.
func (r *Runner) tableNamed(name string) (dataset.Info, bool) {
	list, _ := r.opt.Datasets.List()
	i := slices.IndexFunc(list, func(in dataset.Info) bool { return in.ID == name || in.Name == name })
	if i < 0 {
		return dataset.Info{}, false
	}
	return list[i], true
}

// columnList is a table's columns.
func columnList(cols []dataset.Column) string {
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}
