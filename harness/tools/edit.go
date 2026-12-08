package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/schema"
)

var editSchema = schema.Obj(schema.Properties{
	"path": schema.Str(schema.Schema{"description": "Path to the file to edit (relative or absolute)"}),
	"edits": schema.Arr(schema.Obj(schema.Properties{
		"oldText": schema.Str(schema.Schema{"description": "Exact text for one targeted replacement. It must be unique in the original file and must not overlap with any other edits[].oldText in the same call."}),
		"newText": schema.Str(schema.Schema{"description": "Replacement text for this targeted edit."}),
	}, schema.Schema{"open": true}), schema.Schema{"description": "One or more targeted replacements. Each edit is matched against the original file, not incrementally. Do not include overlapping or nested edits. If two changes touch the same block or nearby lines, merge them into one edit instead."}),
}, schema.Schema{"open": true})

// EditOperations are how edit reaches files.
type EditOperations interface {
	ReadFile(path string) ([]byte, error)
	WriteFile(path, content string) error
	// Access fails unless the file can be read and written.
	Access(path string) error
}

type localEditOperations struct{}

func (localEditOperations) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (localEditOperations) WriteFile(path, content string) error {
	return writeFileAtomic(path, content)
}
func (localEditOperations) Access(path string) error { return access(path, accessRead|accessWrite) }

// EditToolOptions are edit's options.
type EditToolOptions struct {
	// Operations default to the local file system.
	Operations EditOperations
}

// isSingleEditInput reports whether v is one edit, not a list.
func isSingleEditInput(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, oldOK := m["oldText"].(string)
	_, newOK := m["newText"].(string)
	return oldOK && newOK
}

// PrepareEditArguments turns what models send instead of an edits list
// into one: a list as a JSON string, a single edit, or the old top-level
// oldText and newText, which join the list.
func PrepareEditArguments(args map[string]any) map[string]any {
	if args == nil {
		return args
	}
	args = maps.Clone(args)
	switch edits := args["edits"].(type) {
	case string:
		var parsed any
		if json.Unmarshal([]byte(edits), &parsed) == nil {
			if _, ok := parsed.([]any); ok {
				args["edits"] = parsed
			} else if isSingleEditInput(parsed) {
				args["edits"] = []any{parsed}
			}
		}
	default:
		if isSingleEditInput(edits) {
			args["edits"] = []any{edits}
		}
	}
	oldText, oldOK := args["oldText"].(string)
	newText, newOK := args["newText"].(string)
	if !oldOK || !newOK {
		return args
	}
	list, _ := args["edits"].([]any)
	args["edits"] = append(append([]any(nil), list...), map[string]any{"oldText": oldText, "newText": newText})
	delete(args, "oldText")
	delete(args, "newText")
	return args
}

// editsParam are the validated edits of params.
func editsParam(params map[string]any) ([]Edit, error) {
	list, _ := params["edits"].([]any)
	if len(list) == 0 {
		return nil, errors.New("Edit tool input is invalid. edits must contain at least one replacement.")
	}
	edits := make([]Edit, len(list))
	for i, e := range list {
		m, _ := e.(map[string]any)
		edits[i].OldText, _ = m["oldText"].(string)
		edits[i].NewText, _ = m["newText"].(string)
	}
	return edits, nil
}

// NewEditToolDefinition is the edit tool.
func NewEditToolDefinition(cwd string, o EditToolOptions) extensions.ToolDefinition {
	ops := o.Operations
	if ops == nil {
		ops = localEditOperations{}
	}
	return extensions.ToolDefinition{
		Name:  "edit",
		Label: "edit",
		Description: "Edit a single file using exact text replacement. Every edits[].oldText must match a unique, non-overlapping region of the original file. " +
			"If two changes affect the same block or nearby lines, merge them into one edit instead of emitting overlapping edits. " +
			"Do not include large unchanged regions just to connect distant changes.",
		PromptSnippet: "Make precise file edits with exact text replacement, including multiple disjoint edits in one call",
		PromptGuidelines: []string{
			"Use edit for targeted changes. Batch changes to one file in a single call.",
			"Each edits[].oldText must exactly and uniquely match the original file. Keep matches short and non-overlapping; merge nearby changes without including large unchanged regions.",
		},
		Annotations:         destructive(),
		Parameters:          editSchema,
		ConstrainedSampling: preferJSONSchema,
		PrepareArguments:    PrepareEditArguments,
		Execute: func(ctx context.Context, _ string, params map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
			path, _ := stringParam(params, "path")
			edits, err := editsParam(params)
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			absolutePath, err := ResolveToCwd(path, cwdOf(ec, cwd))
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			return WithFileMutationQueue(absolutePath, func() (agent.AgentToolResult, error) {
				// Aborts are checked between steps, never in one, so the
				// queue stays locked while a step may still finish.
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				if err := ops.Access(absolutePath); err != nil {
					if ctx.Err() != nil {
						return agent.AgentToolResult{}, errAborted
					}
					return agent.AgentToolResult{}, editAccessError(path, err)
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				raw, err := ops.ReadFile(absolutePath)
				if err != nil {
					return agent.AgentToolResult{}, err
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				// The model never includes an invisible BOM in oldText.
				bom, content := splitBom(string(raw))
				normalized := NormalizeToLF(content)
				applied, err := ApplyEditsToNormalizedContent(normalized, edits, path)
				if err != nil {
					return agent.AgentToolResult{}, err
				}
				// Diffed before the write, so the diff cannot fail after it.
				diff := GenerateEditDiff(path, applied.BaseContent, applied.NewContent, applied.Replacements, 4)
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				// Spliced into the original text, so untouched lines keep their
				// line endings. Without any CR the normalized result is final.
				final := applied.NewContent
				if content != normalized {
					final = ApplyReplacementsToOriginal(content, applied.Replacements)
				}
				if err := ops.WriteFile(absolutePath, bom+final); err != nil {
					return agent.AgentToolResult{}, err
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, errAborted
				}
				res := agent.TextResult(fmt.Sprintf("Successfully replaced %d block(s) in %s.", len(edits), path))
				res.Details = &diff
				return res, nil
			})
		},
	}
}
