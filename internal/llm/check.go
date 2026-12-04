package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
	CheckNoModel  = "no_model"  // no model is chosen
	CheckNoKey    = "no_key"    // no key is saved, and the service needs one
	CheckBadKey   = "bad_key"   // the service did not accept the key (401, 403)
	CheckNoCredit = "no_credit" // the account has no money left (402)
	CheckNotFound = "not_found" // no such address or model (404)
	CheckBusy     = "busy"      // a rate limit or the service's own error (429, 5xx): try later
	CheckRejected = "rejected"  // the service refused the request; Detail says why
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
// the tokens it used. It costs a few hundred tokens. key may be empty for
// a service that needs none (Model.KeyOptional). apis is as Send's.
func Check(ctx context.Context, hc *http.Client, apis *APIs, m Model, key string) (CheckResult, Usage) {
	start := time.Now()
	m = m.Normalize()
	key = strings.TrimSpace(key)
	done := func(r CheckResult) CheckResult {
		r.OK = r.Problem == ""
		r.Millis = time.Since(start).Milliseconds()
		return r
	}
	switch {
	case m.Name == "":
		return done(CheckResult{Problem: CheckNoModel}), Usage{}
	case key == "" && !m.KeyOptional():
		return done(CheckResult{Problem: CheckNoKey}), Usage{}
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, checkWait)
	defer cancel()
	t, err := Send(ctx, hc, apis, Request{Model: m, Key: key, System: checkSystem, Tools: []Tool{checkTool},
		Messages: []Message{UserText(checkText)}, Session: NewSession()})
	if err != nil {
		return done(ProblemOf(err)), Usage{}
	}
	if len(t.Message.ToolCalls()) == 0 {
		return done(CheckResult{Problem: CheckNoTools, Detail: short(strings.TrimSpace(t.Message.Text()))}), t.Message.Usage
	}
	return done(CheckResult{}), t.Message.Usage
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
	r := CheckResult{Status: ae.Status, Detail: short(ae.Message)}
	switch {
	case ae.Status == http.StatusUnauthorized || ae.Status == http.StatusForbidden:
		r.Problem = CheckBadKey
	case ae.Status == http.StatusPaymentRequired:
		r.Problem = CheckNoCredit
	case needsResponses(ae):
		// Chat Completions pointed at the Responses API, which the
		// address did not have (sendChatFirst).
		r.Problem = CheckToolsAPI
	case ae.Status == http.StatusNotFound:
		r.Problem = CheckNotFound
	case ae.Status == http.StatusTooManyRequests || ae.Status >= 500:
		r.Problem = CheckBusy
	case toolsUnsupported(ae.Message):
		// "does not support tools", "function calling is not enabled"
		r.Problem = CheckNoTools
	default:
		r.Problem = CheckRejected
	}
	return r
}

// short is s cut to a line's worth.
func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}
