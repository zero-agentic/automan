// Op lint: each batch op against the command catalog and its limits.

package lint

import (
	"math"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// lintOp reports what keeps op from running as the catalog defines it.
func (l *linter) lintOp(op spec.Op, ref spec.Ref) {
	field := func(f spec.Field) spec.Ref { return ref.AtField(string(f)) }
	if !slices.Contains(spec.Tools(), op.Tool) {
		l.err(CodeUnknownOp, field(spec.FieldTool), "op tool %q is not one of %v", op.Tool, spec.Tools())
		return
	}
	cmd, ok := spec.CommandOf(op)
	if !ok {
		// Only an app op's action tells its command.
		if op.Action == "" {
			l.err(CodeOpMissingField, field(spec.FieldAction), "app op needs action (%v)", spec.AppActions)
		} else {
			l.err(CodeOpBadValue, field(spec.FieldAction), "app op action %q is not one of %v", op.Action, spec.AppActions)
		}
		return
	}
	for _, f := range cmd.Required {
		if !op.Has(f) {
			l.err(CodeOpMissingField, field(f), "%s op needs %s", cmd.ID, f)
		}
	}
	if len(cmd.AnyOf) > 0 && !slices.ContainsFunc(cmd.AnyOf, op.Has) {
		l.err(CodeOpMissingField, field(cmd.AnyOf[0]), "%s op needs one of %v", cmd.ID, cmd.AnyOf)
	}
	for _, f := range spec.Fields {
		if op.Has(f) && !cmd.Allows(f) {
			l.err(CodeOpBadValue, field(f), "%s op does not take %s", cmd.ID, f)
		}
	}
	for _, t := range []struct {
		f spec.Field
		v string
	}{{spec.FieldFind, op.Find}, {spec.FieldUntil, op.Until}, {spec.FieldIfShown, op.IfShown},
		{spec.FieldIfNotShown, op.IfNotShown}, {spec.FieldIfOn, op.IfOn}, {spec.FieldIfOff, op.IfOff}} {
		if t.v != "" && strings.TrimSpace(t.v) == "" {
			l.err(CodeOpBadValue, field(t.f), "%s is blank", t.f)
		}
	}
	var conds []spec.Field
	for _, f := range spec.Conditions {
		if op.Has(f) {
			conds = append(conds, f)
		}
	}
	if len(conds) > 1 {
		l.err(CodeOpTwoConditions, field(conds[1]), "op takes one condition, not %v", conds)
	}
	l.opValues(op, field)
}

// opValues reports values outside what phone_batch accepts.
func (l *linter) opValues(op spec.Op, field func(spec.Field) spec.Ref) {
	bad := func(f spec.Field, format string, args ...any) { l.err(CodeOpBadValue, field(f), format, args...) }
	oneOf := func(f spec.Field, v string, values []string) {
		if v != "" && !slices.Contains(values, v) {
			bad(f, "%s %q is not one of %v", f, v, values)
		}
	}
	oneOf(spec.FieldRole, op.Role, spec.Roles)
	oneOf(spec.FieldKey, op.Key, spec.Keys)
	oneOf(spec.FieldDirection, op.Direction, spec.Directions)
	if op.Scale != 0 && (math.IsNaN(op.Scale) || op.Scale < spec.MinScale || op.Scale > spec.MaxScale || op.Scale == 1) {
		bad(spec.FieldScale, "scale %g must be between %g and %g, and not 1", op.Scale, spec.MinScale, spec.MaxScale)
	}
	if op.MaxSwipes < 0 || op.MaxSwipes > spec.MaxSwipes {
		bad(spec.FieldMaxSwipes, "max_swipes %d must be between 1 and %d", op.MaxSwipes, spec.MaxSwipes)
	}
	if op.TimeoutMS < 0 || op.TimeoutMS > spec.MaxTimeoutMS {
		bad(spec.FieldTimeoutMS, "timeout_ms %d must be between 0 and %d", op.TimeoutMS, spec.MaxTimeoutMS)
	}
	if op.Tool == "app" && op.Action == "clear" && l.flow.Platform == "ios" {
		// An iPhone clears by installing again, which a batch op cannot.
		bad(spec.FieldAction, "%s", "an iPhone cannot clear an app's data in a batch: it clears by installing the app again from its files")
	}
}
