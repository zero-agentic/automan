package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// CheckResult is how a model answered Check.
type CheckResult struct {
	// OK says the model answered and called the tool it was given.
	OK bool `json:"ok"`
	// Problem names what went wrong, one of the Check constants, for the
	// screens to say in the person's language; empty when OK.
	Problem string `json:"problem,omitempty"`
	// Detail is the service's own words, or the network's, for Problem;
	// never the key.
	Detail string `json:"detail,omitempty"`
	// Status is the HTTP status the service answered with, 0 for none.
	Status int `json:"status,omitempty"`
	// Millis is how long the check took.
	Millis int64 `json:"ms"`
}

// The problems of CheckResult.
const (
	CheckNoModel = "no_model" // no model is chosen
	CheckNoKey   = "no_key"   // no key is saved, and the service needs one
	CheckBadKey  = "bad_key"  // the service did not accept the key (401)
	// CheckForbidden: the service refused the request (403). The key may
	// not be allowed to use the model, or the service may not take
	// requests from the person's country, region or network (Groq, for
	// one, does not serve every country). Detail says why.
	CheckForbidden = "forbidden"
	CheckNoCredit  = "no_credit" // the account has no money left (402)
	CheckNotFound  = "not_found" // no such address or model (404)
	CheckBusy      = "busy"      // a rate limit or the service's own error (429, 5xx): try later
	CheckRejected  = "rejected"  // the service refused the request otherwise; Detail says why
	// CheckNoTools: the model answered without calling the tool (Status
	// 0), or the service said the model takes no tools.
	CheckNoTools = "no_tools"
	// CheckToolsAPI: the service lets the model call tools only through
	// OpenAI's Responses API, or only with its reasoning off, and the
	// address had no Responses API to ask instead. Detail is what the
	// service said.
	CheckToolsAPI    = "tools_api"
	CheckUnreachable = "unreachable" // no answer from the address
	CheckBadAnswer   = "bad_answer"  // an answer Automan could not read
)

// checkWait bounds a check, its retries after a rate limit included.
const checkWait = 45 * time.Second

// checkTool is the one tool a check offers.
var checkTool = Tool{
	Name:        "ready",
	Description: "Say that you are ready.",
	Parameters: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"word": map[string]any{"type": "string", "description": "The word ready."},
		},
		"required": []string{"word"},
	},
}

const (
	checkSystem = "You are being checked before you operate a phone through tools. Call the ready tool once, with the word ready."
	checkText   = "Call the ready tool now."
)

// Check sends the model m one tiny request with one tool and reports
// whether it answered and called the tool: what a task needs of it, and
// the tokens it used. It costs a few hundred tokens. It asks ms with o,
// whose key is key.
func Check(ctx context.Context, ms *Models, m Model, key string, o Options) (CheckResult, Usage) {
	start := time.Now()
	key = strings.TrimSpace(key)
	done := func(r CheckResult) CheckResult {
		r.OK = r.Problem == ""
		r.Millis = time.Since(start).Milliseconds()
		return r
	}
	if m.ID == "" {
		return done(CheckResult{Problem: CheckNoModel}), Usage{}
	}
	ctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	o.APIKey, o.SessionID = key, NewSession()
	msg, err := ms.Complete(ctx, m, Context{SystemPrompt: checkSystem, Tools: []Tool{checkTool}, Messages: []Message{UserText(checkText)}}, o)
	if err != nil {
		return done(ProblemOf(err)), Usage{}
	}
	if len(msg.ToolCalls()) == 0 {
		return done(CheckResult{Problem: CheckNoTools, Detail: short(strings.TrimSpace(msg.Text()))}), msg.Usage
	}
	return done(CheckResult{}), msg.Usage
}

// checkProblems are the problems of the kinds of APIError.
var checkProblems = map[ErrorKind]string{
	ErrAuth:        CheckBadKey,
	ErrForbidden:   CheckForbidden,
	ErrCredit:      CheckNoCredit,
	ErrToolsAPI:    CheckToolsAPI, // the address had no Responses API to ask instead (sendChatFirst)
	ErrNotFound:    CheckNotFound,
	ErrRate:        CheckBusy,
	ErrServer:      CheckBusy,
	ErrNoTools:     CheckNoTools,
	ErrOverflow:    CheckRejected,
	ErrRejected:    CheckRejected,
	ErrUnreachable: CheckUnreachable,
	ErrBadAnswer:   CheckBadAnswer,
}

// ProblemOf is the problem of a failed request to a model, as a check
// reports it.
func ProblemOf(err error) CheckResult {
	var ae *APIError
	if !errors.As(err, &ae) {
		var se *json.SyntaxError
		if errors.As(err, &se) || strings.Contains(err.Error(), "not JSON") {
			return CheckResult{Problem: CheckBadAnswer, Detail: short(err.Error())}
		}
		return CheckResult{Problem: CheckUnreachable, Detail: short(err.Error())}
	}
	// A request the service refused is never a model that answered
	// without a tool: Detail keeps what the service said.
	problem, ok := checkProblems[ae.Kind]
	if !ok {
		problem = CheckRejected
	}
	return CheckResult{Problem: problem, Status: ae.Status, Detail: short(ae.Message)}
}

// short is s cut to a line's worth.
func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}
