package harness

import (
	"context"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/llm"
)

// ruleTool is the one tool TableRule offers, which the model answers with.
var ruleTool = llm.Tool{
	Name:        "table_rule",
	Description: "Give the rule that turns each line of the text into a row of a table.",
	Parameters: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"columns": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "The names of the columns, in order: short, in the language of the text, at most 40 characters each, all different.",
			},
			"pattern": map[string]any{
				"type":        "string",
				"description": "A Go (RE2) regular expression that matches one whole data line, with exactly one capturing group for each column, in the order of columns. Use (?:...) for any other group. No lookaround and no backreferences.",
			},
			"skip": map[string]any{
				"type":        "integer",
				"description": "How many of the first lines are titles or headers, not data.",
			},
		},
		"required": []string{"columns", "pattern", "skip"},
	},
}

const ruleSystem = `You read the first lines of text a person pasted, which holds the rows of a table in a loose format: accounts, passwords, codes, names. Call the table_rule tool once with the columns of the table and a pattern that matches every data line and captures each value.

Capture only the values, without the labels, separators and spaces around them. Name each column after what its values are, in the language of the labels. A column of passwords, codes or keys has a name that says so, as 密码 or Password. Make the pattern loose enough for the variations you see between lines, such as spaces, full-width or half-width colons, and a different number of dashes.`

// TableRule asks the model of cfg for a rule that reads sample, the first
// lines of a pasted table (dataset.Sample), with the key Options.Key gives,
// and counts what it used in Options.Usage. It blocks: call it off the UI's
// thread. A model that called no tool is CheckNoTools; a rule it gave that
// cannot be used is found by dataset.Rule.Apply.
func (r *Runner) TableRule(ctx context.Context, cfg Config, sample string) (dataset.Rule, llm.CheckResult) {
	cfg = cfg.Normalize()
	m := cfg.LLM()
	if m.Name == "" {
		return dataset.Rule{}, llm.CheckResult{Problem: llm.CheckNoModel}
	}
	key := ""
	if r.opt.Key != nil {
		k, err := r.opt.Key(ctx, cfg.KeyName())
		if err != nil && !cfg.KeyOptional() {
			return dataset.Rule{}, llm.CheckResult{Problem: llm.CheckNoKey}
		}
		key = k
	}
	t, err := r.opt.Models.Complete(ctx, m, llm.Context{SystemPrompt: ruleSystem, Tools: []llm.Tool{ruleTool}, Messages: []llm.Message{llm.UserText(sample)}},
		llm.Options{APIKey: key, SessionID: llm.NewSession(), HTTPClient: r.opt.HTTPClient, Learned: r.opt.Learned})
	if err != nil {
		return dataset.Rule{}, llm.ProblemOf(err)
	}
	r.opt.Usage.Add(time.Now(), m, t.Usage)
	for _, c := range t.ToolCalls() {
		if c.Name == ruleTool.Name {
			return ruleOf(c.Arguments), llm.CheckResult{OK: true}
		}
	}
	return dataset.Rule{}, llm.CheckResult{Problem: llm.CheckNoTools}
}

// ruleOf reads the rule from the tool's arguments; what is missing stays
// empty.
func ruleOf(args map[string]any) dataset.Rule {
	var rule dataset.Rule
	cols, _ := args["columns"].([]any)
	for _, c := range cols {
		s, _ := c.(string)
		rule.Columns = append(rule.Columns, s)
	}
	rule.Pattern, _ = args["pattern"].(string)
	skip, _ := args["skip"].(float64)
	rule.Skip = int(skip)
	return rule
}
