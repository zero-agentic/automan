// Diagnostics: what Lint reports, and how severe it is.

package lint

import "github.com/zero-agentic/automan/internal/rpa/spec"

// Severity classifies a Lint diagnostic.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Diagnostic is one finding reported by Lint.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	Code     Code     `json:"code"`
	Ref      spec.Ref `json:"ref"`
	Message  string   `json:"message"` // English, for logs and agents
}

// Errors filters diagnostics to SeverityError entries.
func Errors(diags []Diagnostic) []Diagnostic {
	var out []Diagnostic
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, d)
		}
	}
	return out
}
