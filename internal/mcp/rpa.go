// The phone_rpa_* tools: listing and running RPA flows for outside MCP agents.

package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/gateway"
)

// FlowSummary describes one saved RPA flow under ~/.automan/rpa/.
type FlowSummary struct {
	ID        string
	Name      string
	Platform  string
	Transport string
	Steps     int
	Teardown  int
}

// FlowRunRequest asks Automan to run an RPA flow on one phone.
type FlowRunRequest struct {
	Agent  gateway.AgentInfo
	Device string
	FlowID string
	YAML   string
	Vars   map[string]string
}

// RPA runs flows for outside MCP agents.
type RPA interface {
	ListFlows() ([]FlowSummary, error)
	// RunFlowFor checks the flow and starts it, returning at once with its
	// task (TaskFlow), which the asking agent follows with phone_task_*.
	RunFlowFor(req FlowRunRequest) (Task, error)
}

// SetRPA enables phone_rpa_* tools through w; nil disables them.
func (s *Server) SetRPA(w RPA) {
	s.mu.Lock()
	s.rpa = w
	s.mu.Unlock()
}

type rpaListIn struct{}

type rpaRunIn struct {
	Device string            `json:"device,omitempty" jsonschema:"Device id or name from phone_list; omitted uses the only connected phone."`
	FlowID string            `json:"flow_id,omitempty" jsonschema:"Saved flow id from phone_rpa_list."`
	YAML   string            `json:"yaml,omitempty" jsonschema:"Inline flow YAML (version: 1, name, steps, optional guards, popups, preflight, teardown)."`
	Vars   map[string]string `json:"vars,omitempty" jsonschema:"Input variable values for {{var}} placeholders."`
}

func (s *Server) addRPATools(srv *sdk.Server, remote bool) {
	readOnly := &sdk.ToolAnnotations{ReadOnlyHint: true}

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "phone_rpa_list",
		Title:       "List RPA flows",
		Description: "List saved RPA flows (~/.automan/rpa/*.yaml) with their id, name, platform, transport, and step counts.",
		InputSchema: schema[rpaListIn](nil),
		Annotations: readOnly,
	}, func(ctx context.Context, req *sdk.CallToolRequest, _ rpaListIn) (*sdk.CallToolResult, any, error) {
		flows, _, res := s.rpaAgent(req, remote)
		if res != nil {
			return res, nil, nil
		}
		list, err := flows.ListFlows()
		if err != nil {
			return render(&gateway.Result{Error: gateway.ErrInternal, Message: err.Error()}), nil, nil
		}
		if len(list) == 0 {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "No saved flows."}}}, nil, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%d saved flows:\n", len(list))
		for _, it := range list {
			meta := []string{fmt.Sprintf("%d steps", it.Steps)}
			if it.Teardown > 0 {
				meta = append(meta, fmt.Sprintf("%d teardown", it.Teardown))
			}
			if it.Platform != "" {
				meta = append(meta, it.Platform)
			}
			if it.Transport != "" {
				meta = append(meta, it.Transport)
			}
			fmt.Fprintf(&b, "- %s (%s): %s\n", it.ID, it.Name, strings.Join(meta, ", "))
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: strings.TrimSpace(b.String())}}}, nil, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:  "phone_rpa_run",
		Title: "Run an RPA flow on a phone",
		Description: "Start a saved or inline RPA flow (preflight, ordered steps with their guards and checks, mandatory teardown) on a phone under all gateway policies, approvals and blocked apps. " +
			"Returns at once with a task_id; follow it with phone_task_wait until it ends.",
		InputSchema: schema[rpaRunIn](nil),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolp(true), OpenWorldHint: boolp(true)},
	}, func(ctx context.Context, req *sdk.CallToolRequest, in rpaRunIn) (*sdk.CallToolResult, any, error) {
		flows, agent, res := s.rpaAgent(req, remote)
		if res != nil {
			return res, nil, nil
		}
		if strings.TrimSpace(in.FlowID) == "" && strings.TrimSpace(in.YAML) == "" {
			return render(&gateway.Result{Error: gateway.ErrInvalidArgument, Message: "flow_id or yaml is required."}), nil, nil
		}
		device, res := s.taskDevice(strings.TrimSpace(in.Device))
		if res != nil {
			return res, nil, nil
		}
		agent.Owner = s.session(req, remote)
		t, err := flows.RunFlowFor(FlowRunRequest{
			Agent:  agent,
			Device: device,
			FlowID: strings.TrimSpace(in.FlowID),
			YAML:   in.YAML,
			Vars:   in.Vars,
		})
		if err != nil {
			if te, ok := err.(*TaskError); ok {
				return render(&gateway.Result{Error: te.Code, Message: te.Message}), nil, nil
			}
			return render(&gateway.Result{Error: gateway.ErrInternal, Message: err.Error()}), nil, nil
		}
		return s.taskResult(t, 0, fmt.Sprintf("Automan started “%s” on %s. The person sees it in Automan. Follow it with phone_task_wait.",
			oneLine(t.Task, 120), s.phoneName(t.Device))), nil, nil
	})
}

func (s *Server) rpaAgent(req *sdk.CallToolRequest, remote bool) (RPA, gateway.AgentInfo, *sdk.CallToolResult) {
	s.mu.Lock()
	flows := s.rpa
	_, builtin := s.builtin[req.Session]
	agent := s.agentLocked(req, remote)
	s.mu.Unlock()
	switch {
	case builtin:
		return nil, agent, render(&gateway.Result{Error: gateway.ErrUnsupported, Message: "Automan's own phone operator runs no nested flows."})
	case flows == nil:
		return nil, agent, render(&gateway.Result{Error: gateway.ErrUnsupported,
			Message: "RPA flows over MCP require Automan's window to be open so the person can follow and approve steps."})
	}
	return flows, agent, nil
}
