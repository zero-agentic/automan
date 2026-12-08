package ai

import (
	"fmt"
	"net/http"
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
	ErrAuth ErrorKind = "auth" // the key was not accepted (401)
	// ErrForbidden: the service refused the request (403), which the same
	// key may get through from another region or for another model.
	ErrForbidden ErrorKind = "forbidden"
	ErrCredit    ErrorKind = "credit"    // the account has no money left (402)
	ErrNotFound  ErrorKind = "not_found" // no such address or model (404)
	ErrRate      ErrorKind = "rate"      // a rate limit (429)
	ErrServer    ErrorKind = "server"    // the service's own error (5xx)
	// ErrToolsAPI: the model calls tools only through OpenAI's Responses
	// API, or only with its reasoning off.
	ErrToolsAPI ErrorKind = "tools_api"
	// ErrNoTools: the model takes no tools ("does not support tools",
	// "function calling is not enabled").
	ErrNoTools ErrorKind = "no_tools"
	// ErrOverflow: the conversation outgrew what the model can read.
	ErrOverflow ErrorKind = "overflow"
	ErrRejected ErrorKind = "rejected" // any other refusal of the request
	// ErrUnreachable: the service could not be reached, or its answer
	// broke off or stopped coming.
	ErrUnreachable ErrorKind = "unreachable"
	// ErrBadAnswer: the service answered with something that is not an
	// answer of its API.
	ErrBadAnswer ErrorKind = "bad_answer"
)
