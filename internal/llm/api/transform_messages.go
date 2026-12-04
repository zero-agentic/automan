package api

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"

	"github.com/zero-agentic/automan/internal/llm"
)

// A conversation may change models between requests. Every turn of the
// model's keeps its blocks (AssistantMessage.Content), which any API takes
// in part, and the API's own form of it (Raw), which only some requests may
// send back. A request sends a turn as it came when the turn is the
// request's API's and its model wrote it, or another model of Anthropic's
// own service did: that API itself leaves out the thinking a model cannot
// read, and a turn stripped of it would lose that reasoning for good. Any
// other turn goes as its text and calls, without its reasoning, and with
// call ids every API takes.

// replays reports whether m, a turn of the model's, goes back as it came
// (Raw) in a request of r over api.
func replays(m llm.AssistantMessage, r request, api llm.API) bool {
	if len(m.Raw) == 0 || m.API != api {
		return false
	}
	return m.Provider == r.Model.Service && (m.Model == r.Model.Name || api == llm.APIAnthropicMessages && m.Provider == llm.Anthropic)
}

// foreign reports whether another model than r's wrote m, a turn of the
// model's.
func foreign(m llm.AssistantMessage, r request) bool {
	return m.Provider != r.Model.Service || m.Model != r.Model.Name
}

// callIDPattern is what a call's id may be on every API: Anthropic's
// pattern, within Chat Completions' length.
var callIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

// callIDs are the ids a request of r over api gives the calls of the turns
// it does not send as they came, where an id is not one every API takes:
// the old id to the new, which the results of those calls take too.
func callIDs(r request, api llm.API) map[string]string {
	var out map[string]string
	for _, msg := range r.Messages {
		m, ok := msg.(llm.AssistantMessage)
		if !ok || replays(m, r, api) || !foreign(m, r) {
			continue
		}
		for _, c := range m.ToolCalls() {
			if callIDPattern.MatchString(c.ID) {
				continue
			}
			if out == nil {
				out = map[string]string{}
			}
			sum := sha256.Sum256([]byte(c.ID))
			out[c.ID] = "call_" + hex.EncodeToString(sum[:12])
		}
	}
	return out
}

// renamed is id as the request gives it.
func renamed(ids map[string]string, id string) string {
	if n, ok := ids[id]; ok {
		return n
	}
	return id
}

// skipped reports whether a request of r over api leaves m, a turn of the
// model's, out: another model's turn with neither text nor calls, which an
// API may refuse as empty and which says nothing.
func skipped(m llm.AssistantMessage, r request, api llm.API) bool {
	return m.Text() == "" && len(m.ToolCalls()) == 0 && foreign(m, r) && !replays(m, r, api)
}
