package operator

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
)

// A row of a job with output fields brings values back in finish: outputs,
// an object with a typed property for each field, and unsure, the fields the
// model doubts. The operator checks them: a number or a yes/no that does not
// parse is kept unsure with its text, an image names a file the row saved,
// and a text passes the job's masks like a summary.

// Names of finish's arguments for a row's outputs.
const (
	outputsArg = "outputs"
	unsureArg  = "unsure"
)

// withOutputs is finish t with the arguments for the fields.
func withOutputs(t ai.Tool, fields []OutputField) ai.Tool {
	if len(fields) == 0 {
		return t
	}
	props := map[string]any{}
	for k, v := range t.Parameters["properties"].(map[string]any) {
		props[k] = v
	}
	values := map[string]any{}
	names := make([]any, len(fields))
	for i, f := range fields {
		names[i] = f.Name
		switch f.Type {
		case FieldNumber:
			values[f.Name] = map[string]any{"type": "number", "description": "A number."}
		case FieldBool:
			values[f.Name] = map[string]any{"type": "boolean", "description": "Yes (true) or no (false)."}
		case FieldImage:
			values[f.Name] = map[string]any{"type": "string", "description": "The name of a screenshot you saved in this task (phone_screenshot with a path)."}
		default:
			values[f.Name] = map[string]any{"type": "string", "description": fmt.Sprintf("Text, at most %d characters.", MaxValueText)}
		}
	}
	props[outputsArg] = map[string]any{"type": "object", "properties": values,
		"description": "What the task brings back, a value for each field you found. Leave out a field you could not find; never guess one."}
	props[unsureArg] = map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": names},
		"description": "The fields of outputs you are not sure of: the person checks them."}
	c := t
	required, _ := t.Parameters["required"].([]any)
	c.Parameters = map[string]any{"type": "object", "properties": props, "required": slices.Clone(required)}
	return c
}

// outputs reads finish's outputs for the row's fields: the values, or why
// one is refused, which the model is told.
func (ru *run) outputs(args map[string]any) (map[string]Value, string) {
	j := ru.req.job
	if j == nil || len(j.outputs) == 0 {
		return nil, ""
	}
	given, _ := args[outputsArg].(map[string]any)
	var doubted []string
	if list, ok := args[unsureArg].([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				doubted = append(doubted, s)
			}
		}
	}
	out := map[string]Value{}
	for _, f := range j.outputs {
		raw, ok := given[f.Name]
		if !ok || raw == nil {
			continue
		}
		v, why := ru.value(f, raw)
		if why != "" {
			return nil, why
		}
		if slices.Contains(doubted, f.Name) {
			v.Unsure = true
		}
		out[f.Name] = v
	}
	return out, ""
}

// value is one field's value as the model gave it. A number or a yes/no
// that holds a secret value stays its masked text, unsure.
func (ru *run) value(f OutputField, raw any) (Value, string) {
	text := strings.TrimSpace(fmt.Sprint(raw))
	if n, ok := raw.(float64); ok {
		text = strconv.FormatFloat(n, 'f', -1, 64)
	}
	if f.Type == FieldNumber || f.Type == FieldBool {
		// A secret value is kept masked, and not read as a value.
		if masked := ru.scrub(text); masked != text {
			return Value{Text: cut(masked, MaxValueText), Unsure: true}, ""
		}
	}
	switch f.Type {
	case FieldNumber:
		if n, ok := raw.(float64); ok {
			return Value{Number: &n}, ""
		}
		if n, ok := dataset.ParseNumber(text); ok {
			return Value{Number: &n}, ""
		}
		return Value{Text: cut(text, MaxValueText), Unsure: true}, ""
	case FieldBool:
		if b, ok := raw.(bool); ok {
			return Value{Bool: &b}, ""
		}
		if b, ok := dataset.ParseBool(text); ok {
			return Value{Bool: &b}, ""
		}
		return Value{Text: cut(text, MaxValueText), Unsure: true}, ""
	case FieldImage:
		file, why := ru.savedFile(text)
		if why != "" {
			return Value{}, fmt.Sprintf("outputs.%s: %s", f.Name, why)
		}
		return Value{File: file}, ""
	}
	return Value{Text: cut(ru.scrub(text), MaxValueText)}, ""
}

// savedFile is the path in the phone's folder of a file the row saved, from
// the name the model gave, or why it is no such file.
func (ru *run) savedFile(name string) (string, string) {
	j := ru.req.job
	dir := rowDir(j.id, j.row)
	name = strings.TrimPrefix(filepath.ToSlash(name), "/")
	if name == "" || slices.Contains(strings.Split(name, "/"), "..") {
		return "", "name a screenshot you saved in this task"
	}
	rel := path.Clean(name)
	if !strings.HasPrefix(rel, dir+"/") {
		if strings.Contains(rel, "/") {
			return "", "the file is outside this task's folder " + dir + "; name a screenshot you saved in this task"
		}
		rel = dir + "/" + rel
	}
	var base string
	if ru.r.opt.Phones != nil {
		base = ru.r.opt.Phones.FilesDir(ru.req.Device)
	}
	if base == "" {
		return "", "Automan keeps no folder for this phone's files"
	}
	if fi, err := os.Lstat(filepath.Join(base, filepath.FromSlash(rel))); err != nil || !fi.Mode().IsRegular() {
		return "", "no file " + rel + " was saved in this task"
	}
	return rel, ""
}
