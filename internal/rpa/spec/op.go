// Ops: the deterministic phone_batch operations of a batch step.

package spec

import "slices"

// Op mirrors a phone_batch step (internal/gateway/batchstep.go).
type Op struct {
	Tool       string   `yaml:"tool" json:"tool"`
	App        string   `yaml:"app,omitempty" json:"app,omitempty"`
	Action     string   `yaml:"action,omitempty" json:"action,omitempty"`
	Language   string   `yaml:"language,omitempty" json:"language,omitempty"`
	Find       string   `yaml:"find,omitempty" json:"find,omitempty"`
	Role       string   `yaml:"role,omitempty" json:"role,omitempty"`
	LongPress  bool     `yaml:"long_press,omitempty" json:"long_press,omitempty"`
	Scale      float64  `yaml:"scale,omitempty" json:"scale,omitempty"`
	Text       string   `yaml:"text,omitempty" json:"text,omitempty"`
	Any        []string `yaml:"any,omitempty" json:"any,omitempty"`
	Submit     bool     `yaml:"submit,omitempty" json:"submit,omitempty"`
	Append     bool     `yaml:"append,omitempty" json:"append,omitempty"`
	Direction  string   `yaml:"direction,omitempty" json:"direction,omitempty"`
	Until      string   `yaml:"until,omitempty" json:"until,omitempty"`
	MaxSwipes  int      `yaml:"max_swipes,omitempty" json:"max_swipes,omitempty"`
	Key        string   `yaml:"key,omitempty" json:"key,omitempty"`
	Gone       bool     `yaml:"gone,omitempty" json:"gone,omitempty"`
	TimeoutMS  int      `yaml:"timeout_ms,omitempty" json:"timeout_ms,omitempty"`
	IfShown    string   `yaml:"if_shown,omitempty" json:"if_shown,omitempty"`
	IfNotShown string   `yaml:"if_not_shown,omitempty" json:"if_not_shown,omitempty"`
	IfOn       string   `yaml:"if_on,omitempty" json:"if_on,omitempty"`
	IfOff      string   `yaml:"if_off,omitempty" json:"if_off,omitempty"`
	Intent     string   `yaml:"intent,omitempty" json:"intent,omitempty"`
}

// ToMap converts op into the JSON/MCP map representation for phone_batch.
func (op Op) ToMap() map[string]any {
	m := map[string]any{"tool": op.Tool}
	set := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	set("app", op.App)
	set("action", op.Action)
	set("language", op.Language)
	set("find", op.Find)
	set("role", op.Role)
	if op.LongPress {
		m["long_press"] = true
	}
	if op.Scale != 0 {
		m["scale"] = op.Scale
	}
	set("text", op.Text)
	if len(op.Any) > 0 {
		m["any"] = slices.Clone(op.Any)
	}
	if op.Submit {
		m["submit"] = true
	}
	if op.Append {
		m["append"] = true
	}
	set("direction", op.Direction)
	set("until", op.Until)
	if op.MaxSwipes > 0 {
		m["max_swipes"] = op.MaxSwipes
	}
	set("key", op.Key)
	if op.Gone {
		m["gone"] = true
	}
	if op.TimeoutMS > 0 {
		m["timeout_ms"] = op.TimeoutMS
	}
	set("if_shown", op.IfShown)
	set("if_not_shown", op.IfNotShown)
	set("if_on", op.IfOn)
	set("if_off", op.IfOff)
	set("intent", op.Intent)
	return m
}

// Clone returns a deep copy of op.
func (op Op) Clone() Op {
	op.Any = slices.Clone(op.Any)
	return op
}
