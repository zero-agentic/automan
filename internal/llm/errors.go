package llm

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// APIError is an error the API answered with, of a Kind that errors.Is
// tells: errors.Is(err, ErrAuth).
type APIError struct {
	Kind ErrorKind
	// Status is the HTTP status of the answer; 0 for an error the API
	// gave in a successful answer (ErrOverflow).
	Status     int
	Message    string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	if e.Status == 0 {
		return e.Message
	}
	s := fmt.Sprintf("the API answered %d %s", e.Status, http.StatusText(e.Status))
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// Is reports whether e is of the kind target.
func (e *APIError) Is(target error) bool {
	k, ok := target.(ErrorKind)
	return ok && e.Kind == k
}

// ErrorKind is what kind of error an API answered with.
type ErrorKind string

func (k ErrorKind) Error() string { return string(k) }

const (
	ErrAuth     ErrorKind = "auth"      // the key was not accepted (401, 403)
	ErrCredit   ErrorKind = "credit"    // the account has no money left (402)
	ErrNotFound ErrorKind = "not_found" // no such address or model (404)
	ErrRate     ErrorKind = "rate"      // a rate limit (429)
	ErrServer   ErrorKind = "server"    // the service's own error (5xx)
	// ErrToolsAPI: the model calls tools only through OpenAI's Responses
	// API, or only with its reasoning off.
	ErrToolsAPI ErrorKind = "tools_api"
	// ErrNoTools: the model takes no tools ("does not support tools",
	// "function calling is not enabled").
	ErrNoTools ErrorKind = "no_tools"
	// ErrOverflow: the conversation outgrew what the model can read.
	ErrOverflow ErrorKind = "overflow"
	ErrRejected ErrorKind = "rejected" // any other refusal of the request
)

// kindOf is the kind of an error answered with status and message.
func kindOf(status int, message string) ErrorKind {
	m := strings.ToLower(message)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ErrAuth
	case status == http.StatusPaymentRequired:
		return ErrCredit
	case status >= 400 && status < 500 && status != http.StatusTooManyRequests && pointsAtResponses(m):
		// "Function tools with reasoning effort are not supported for …
		// in /v1/chat/completions. To use function tools, use
		// /v1/responses or set reasoning_effort to 'none'."
		return ErrToolsAPI
	case status == http.StatusNotFound:
		return ErrNotFound
	case status == http.StatusTooManyRequests:
		return ErrRate
	case status >= 500:
		return ErrServer
	case toolsUnsupported(m):
		return ErrNoTools
	}
	return ErrRejected
}

// pointsAtResponses reports whether a service's message, lowercase, says
// the model calls tools only through the Responses API, or only without
// reasoning.
func pointsAtResponses(m string) bool {
	if strings.Contains(m, "/responses") || strings.Contains(m, "responses api") {
		return true
	}
	return strings.Contains(m, "reasoning") && mentionsTools(m)
}

// mentionsTools reports whether a message of the service's, lowercase,
// speaks of tools.
func mentionsTools(m string) bool {
	return strings.Contains(m, "tool") || strings.Contains(m, "function")
}

// toolsRefused reports whether an error's message is about the request's
// tools or the model's reasoning, not its pictures: a request with
// screenshots that failed so is not one to send again without them.
func toolsRefused(msg string) bool {
	m := strings.ToLower(msg)
	return mentionsTools(m) || strings.Contains(m, "reasoning") || strings.Contains(m, "/responses")
}

// toolsUnsupported reports whether the service's message, lowercase, says
// the model takes no tools.
func toolsUnsupported(m string) bool {
	if !mentionsTools(m) {
		return false
	}
	for _, s := range []string{"support", "not enabled", "not available", "not allowed", "disabled"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}
