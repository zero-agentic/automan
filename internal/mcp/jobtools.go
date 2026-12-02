package mcp

import (
	"context"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The rows of a batch job connect to a server of their own (ConnectJob):
// Automan's tools, and phone_type and a phone_batch's type steps taking
// column, the name of a secret column of the job's table, in place of text.
// Automan types the cell and the agent never has it. No other server lists
// column.

// columnDescription is the property's description, and the note that goes
// with phone_type's and phone_batch's.
const (
	columnDescription = "The name of a secret column of the job's table, as the task lists it, instead of text: Automan types its value for this row without showing it to you. " +
		"Only in the apps and on the phones the person authorized for the job; elsewhere it returns blocked_by_policy."
	columnNote = " For a secret of the job's table, pass column instead of text: Automan types it and you never see it."
)

// jobTypeIn is phone_type's call on a job's server.
type jobTypeIn struct {
	typeIn
	Column string `json:"column,omitempty"`
}

type jobBatchStep struct {
	batchStep
	Column string `json:"column,omitempty"`
}

type jobBatchIn struct {
	Device string         `json:"device,omitempty"`
	Intent string         `json:"intent,omitempty"`
	Steps  []jobBatchStep `json:"steps"`
}

// newJobSDK returns the SDK server of a job's rows.
func (s *Server) newJobSDK() *sdk.Server {
	srv := s.newSDK(false)

	t := typeTool()
	t.Description += columnNote
	ts := t.InputSchema.(*jsonschema.Schema)
	ts.Properties["column"] = &jsonschema.Schema{Type: "string", Description: columnDescription}
	ts.Required = slices.DeleteFunc(ts.Required, func(r string) bool { return r == "text" })
	sdk.AddTool(srv, t, func(ctx context.Context, req *sdk.CallToolRequest, in jobTypeIn) (*sdk.CallToolResult, any, error) {
		a := in.action()
		a.Column = in.Column
		return render(s.session(req, false).Act(ctx, in.call(ctx, req), a)), nil, nil
	})

	b := batchTool()
	b.Description += columnNote
	b.InputSchema.(*jsonschema.Schema).Properties["steps"].Items.Properties["column"] = &jsonschema.Schema{Type: "string", Description: columnDescription}
	sdk.AddTool(srv, b, func(ctx context.Context, req *sdk.CallToolRequest, in jobBatchIn) (*sdk.CallToolResult, any, error) {
		plain := batchIn{Device: in.Device, Intent: in.Intent}
		for _, st := range in.Steps {
			plain.Steps = append(plain.Steps, st.batchStep)
		}
		br, res := batchRequest(ctx, req, plain)
		if res != nil {
			return res, nil, nil
		}
		for i := range br.Steps {
			br.Steps[i].Column = in.Steps[i].Column
		}
		return render(s.session(req, false).Batch(ctx, br)), nil, nil
	})
	return srv
}
