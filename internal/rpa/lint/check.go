// Check lint: each check's kind and the fields it needs.

package lint

import (
	"strings"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// lintCheck reports a check of unknown kind or missing what its kind
// needs; prefix leads the field's path below ref (when., precheck[0].).
func (l *linter) lintCheck(c spec.Check, ref spec.Ref, prefix string) {
	missing := func(field, format string, args ...any) {
		l.err(CodeCheckMissingField, ref.AtField(prefix+field), format, args...)
	}
	switch c.Kind {
	case spec.CheckAppForeground, spec.CheckAppInstalled, spec.CheckAppNotInstalled:
		if strings.TrimSpace(c.App) == "" {
			missing("app", "check %q needs app", c.Kind)
		}
	case spec.CheckTextShown, spec.CheckTextNotShown:
		if strings.TrimSpace(c.Text) == "" && len(c.Any) == 0 {
			missing("text", "check %q needs text or any", c.Kind)
		}
	case spec.CheckSwitchOn, spec.CheckSwitchOff:
		if strings.TrimSpace(c.Text) == "" {
			missing("text", "check %q needs the switch's label as text", c.Kind)
		}
	case spec.CheckTransportUSB:
	case spec.CheckVisualAssert:
		if strings.TrimSpace(c.Prompt) == "" {
			missing("prompt", "check %q needs prompt", c.Kind)
		}
	default:
		l.err(CodeBadCheckKind, ref.AtField(prefix+"kind"), "unknown check kind %q", c.Kind)
	}
}
