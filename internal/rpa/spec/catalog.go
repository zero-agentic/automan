// The command catalog: every op a batch step takes, its fields and limits.

package spec

import (
	"slices"
	"strings"
)

// Group is the library group a command belongs to.
type Group string

const (
	GroupApp     Group = "app"
	GroupGesture Group = "gesture"
	GroupInput   Group = "input"
	GroupWait    Group = "wait"
)

// Field names an op field by its YAML key.
type Field string

const (
	FieldTool       Field = "tool"
	FieldApp        Field = "app"
	FieldAction     Field = "action"
	FieldLanguage   Field = "language"
	FieldFind       Field = "find"
	FieldRole       Field = "role"
	FieldLongPress  Field = "long_press"
	FieldScale      Field = "scale"
	FieldText       Field = "text"
	FieldAny        Field = "any"
	FieldGone       Field = "gone"
	FieldTimeoutMS  Field = "timeout_ms"
	FieldAppend     Field = "append"
	FieldSubmit     Field = "submit"
	FieldDirection  Field = "direction"
	FieldUntil      Field = "until"
	FieldMaxSwipes  Field = "max_swipes"
	FieldKey        Field = "key"
	FieldIfShown    Field = "if_shown"
	FieldIfNotShown Field = "if_not_shown"
	FieldIfOn       Field = "if_on"
	FieldIfOff      Field = "if_off"
)

// Fields lists every op field but intent.
var Fields = []Field{FieldTool, FieldApp, FieldAction, FieldLanguage, FieldFind, FieldRole, FieldLongPress, FieldScale,
	FieldText, FieldAny, FieldAppend, FieldSubmit, FieldDirection, FieldUntil, FieldMaxSwipes, FieldKey, FieldGone,
	FieldTimeoutMS, FieldIfShown, FieldIfNotShown, FieldIfOn, FieldIfOff}

// Conditions are the fields that make an op run only when the screen meets
// them; an op takes at most one.
var Conditions = []Field{FieldIfShown, FieldIfNotShown, FieldIfOn, FieldIfOff}

// Limits phone_batch puts on op values; internal/mcp tests them against the
// gateway's.
const (
	MaxOps           = 50 // ops in one batch step
	MinScale         = 0.25
	MaxScale         = 4.0
	MaxSwipes        = 30
	DefaultMaxSwipes = 10
	MaxTimeoutMS     = 45000
	DefaultTimeoutMS = 10000 // wait_for without timeout_ms
)

// Values phone_batch accepts for an op's role, key, direction and app action.
var (
	Roles      = []string{"button", "input", "text", "image", "list", "switch", "checkbox", "tab", "link", "other"}
	Keys       = []string{"back", "delete", "dpad_down", "dpad_left", "dpad_right", "dpad_up", "enter", "escape", "forward_delete", "home", "page_down", "page_up", "recents", "tab"}
	Directions = []string{"up", "down", "left", "right"}
	AppActions = []string{"stop", "clear", "uninstall"}
)

// Command is one entry of the catalog: an op as the library offers it.
type Command struct {
	ID    string
	Group Group
	// Op is the command's default when it is added.
	Op Op
	// Required fields must be set, and at least one of AnyOf; the fields
	// that tell commands apart (Match) are Op's, not Required's.
	Required []Field
	AnyOf    []Field
	Optional []Field
	// Match reports whether an op is this command.
	Match func(Op) bool
}

// commands is the catalog in library order (design.md §5).
var commands = []Command{
	{ID: "launch", Group: GroupApp, Op: Op{Tool: "launch"}, Required: []Field{FieldApp}, Optional: []Field{FieldLanguage},
		Match: func(op Op) bool { return op.Tool == "launch" }},
	appCommand("app_stop", "stop"),
	appCommand("app_clear", "clear"),
	appCommand("app_uninstall", "uninstall"),
	{ID: "tap", Group: GroupGesture, Op: Op{Tool: "tap"}, Required: []Field{FieldFind}, Optional: []Field{FieldRole},
		Match: func(op Op) bool { return op.Tool == "tap" && !op.LongPress }},
	{ID: "hold", Group: GroupGesture, Op: Op{Tool: "tap", LongPress: true}, Required: []Field{FieldFind}, Optional: []Field{FieldRole},
		Match: func(op Op) bool { return op.Tool == "tap" && op.LongPress }},
	{ID: "swipe", Group: GroupGesture, Op: Op{Tool: "swipe"}, Required: []Field{FieldDirection}, Optional: []Field{FieldFind},
		Match: func(op Op) bool { return op.Tool == "swipe" && op.Until == "" && op.MaxSwipes == 0 }},
	{ID: "swipe_until", Group: GroupGesture, Op: Op{Tool: "swipe", MaxSwipes: DefaultMaxSwipes}, Required: []Field{FieldDirection, FieldUntil}, Optional: []Field{FieldMaxSwipes},
		Match: func(op Op) bool { return op.Tool == "swipe" && (op.Until != "" || op.MaxSwipes != 0) }},
	{ID: "pinch", Group: GroupGesture, Op: Op{Tool: "pinch", Scale: 2}, Required: []Field{FieldFind, FieldScale},
		Match: func(op Op) bool { return op.Tool == "pinch" }},
	{ID: "type", Group: GroupInput, Op: Op{Tool: "type"}, Required: []Field{FieldText}, Optional: []Field{FieldFind, FieldAppend, FieldSubmit},
		Match: func(op Op) bool { return op.Tool == "type" }},
	{ID: "key", Group: GroupInput, Op: Op{Tool: "key"}, Required: []Field{FieldKey},
		Match: func(op Op) bool { return op.Tool == "key" }},
	{ID: "wait_for", Group: GroupWait, Op: Op{Tool: "wait_for"}, AnyOf: []Field{FieldText, FieldAny}, Optional: []Field{FieldTimeoutMS},
		Match: func(op Op) bool { return op.Tool == "wait_for" && !op.Gone }},
	{ID: "wait_gone", Group: GroupWait, Op: Op{Tool: "wait_for", Gone: true}, Required: []Field{FieldText}, Optional: []Field{FieldTimeoutMS},
		Match: func(op Op) bool { return op.Tool == "wait_for" && op.Gone }},
}

func appCommand(id, action string) Command {
	return Command{ID: id, Group: GroupApp, Op: Op{Tool: "app", Action: action}, Required: []Field{FieldApp},
		Match: func(op Op) bool { return op.Tool == "app" && op.Action == action }}
}

// Allows reports whether an op of c may set f: the tool, the fields that
// tell c apart, its required, any-of and optional fields, and a condition.
func (c Command) Allows(f Field) bool {
	return f == FieldTool || c.Op.Has(f) || slices.Contains(c.Required, f) || slices.Contains(c.AnyOf, f) ||
		slices.Contains(c.Optional, f) || slices.Contains(Conditions, f)
}

// Commands returns the catalog in library order.
func Commands() []Command { return slices.Clone(commands) }

// CommandOf returns the command op is, or false when none matches it.
func CommandOf(op Op) (Command, bool) {
	for _, c := range commands {
		if c.Match(op) {
			return c, true
		}
	}
	return Command{}, false
}

// Tools lists the tools the catalog's ops use, each once.
func Tools() []string {
	var out []string
	for _, c := range commands {
		if !slices.Contains(out, c.Op.Tool) {
			out = append(out, c.Op.Tool)
		}
	}
	return out
}

// Has reports whether op sets field to something other than blank.
func (op Op) Has(f Field) bool {
	set := func(s string) bool { return strings.TrimSpace(s) != "" }
	switch f {
	case FieldTool:
		return set(op.Tool)
	case FieldApp:
		return set(op.App)
	case FieldAction:
		return set(op.Action)
	case FieldLanguage:
		return set(op.Language)
	case FieldFind:
		return set(op.Find)
	case FieldRole:
		return set(op.Role)
	case FieldLongPress:
		return op.LongPress
	case FieldScale:
		return op.Scale != 0
	case FieldText:
		return set(op.Text)
	case FieldAny:
		return len(op.Any) > 0
	case FieldGone:
		return op.Gone
	case FieldTimeoutMS:
		return op.TimeoutMS != 0
	case FieldAppend:
		return op.Append
	case FieldSubmit:
		return op.Submit
	case FieldDirection:
		return set(op.Direction)
	case FieldUntil:
		return set(op.Until)
	case FieldMaxSwipes:
		return op.MaxSwipes != 0
	case FieldKey:
		return set(op.Key)
	case FieldIfShown:
		return set(op.IfShown)
	case FieldIfNotShown:
		return set(op.IfNotShown)
	case FieldIfOn:
		return set(op.IfOn)
	case FieldIfOff:
		return set(op.IfOff)
	}
	return false
}
