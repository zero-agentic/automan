package api

import "github.com/zero-agentic/automan/harness/ai"

// thinkingLevel is the level a request of r sets: the conversation's,
// clamped to what the model offers; false when the model does not think
// or the conversation sets none.
func thinkingLevel(r request) (ai.ThinkingLevel, bool) {
	if !r.Model.Reasoning || r.Thinking == "" {
		return "", false
	}
	return ai.ClampThinkingLevel(r.Model, r.Thinking), true
}

// levelValue is what m's API is sent for level l: the model's value, else
// the level's name; false when the model has it as not offered.
func levelValue(m ai.Model, l ai.ThinkingLevel) (string, bool) {
	v, ok := m.ThinkingLevelMap[l]
	switch {
	case !ok:
		return string(l), true
	case v == nil:
		return "", false
	}
	return *v, true
}

// offValue is m's value for off, when the model has one: ok is false when
// the model cannot stop thinking, set when it names its own.
func offValue(m ai.Model) (value string, set, ok bool) {
	v, has := m.ThinkingLevelMap[ai.ThinkingOff]
	switch {
	case !has:
		return "", false, true
	case v == nil:
		return "", false, false
	}
	return *v, true, true
}

// effortTurn reports whether a turn of the model's sets its effort again
// in a request of m: it carries one, and came from m's provider over api.
func effortTurn(t ai.AssistantMessage, m ai.Model, api ai.API) bool {
	return t.Effort != "" && t.API == api && t.Provider == m.Provider
}
