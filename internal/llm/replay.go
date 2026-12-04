package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
)

// A conversation may change models between requests. Every turn of the
// model's keeps its text and calls (Message.Text, Calls), which any API
// takes, and the API's own form of it (Raw), which only some requests may
// send back. A request sends a turn as it came when the turn is the
// request's API's and its model wrote it, or another model of Anthropic's
// own service did: that API itself leaves out the thinking a model cannot
// read, and a turn stripped of it would lose that reasoning for good. Any
// other turn goes as its text and calls, without its reasoning, and with
// call ids every API takes.

// replays reports whether m, a turn of the model's, goes back as it came
// (Raw) in a request of r over api.
func replays(m Message, r Request, api string) bool {
	if len(m.Raw) == 0 || m.API != api {
		return false
	}
	return m.Service == r.Model.Service && (m.Model == r.Model.Name || api == apiMessages && m.Service == Anthropic)
}

// foreign reports whether another model than r's wrote m, a turn of the
// model's.
func foreign(m Message, r Request) bool {
	return m.Service != r.Model.Service || m.Model != r.Model.Name
}

// ownAPI is the API of the last turn r's model wrote, empty when it wrote
// none: a conversation stays on the API its model answered on.
func ownAPI(m Model, msgs []Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == RoleAssistant && msgs[i].Service == m.Service && msgs[i].Model == m.Name {
			return msgs[i].API
		}
	}
	return ""
}

// callIDPattern is what a call's id may be on every API: Anthropic's
// pattern, within Chat Completions' length.
var callIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

// callIDs are the ids a request of r over api gives the calls of the turns
// it does not send as they came, where an id is not one every API takes:
// the old id to the new, which the results of those calls take too.
func callIDs(r Request, api string) map[string]string {
	var out map[string]string
	for _, m := range r.Messages {
		if m.Role != RoleAssistant || replays(m, r, api) || !foreign(m, r) {
			continue
		}
		for _, c := range m.Calls {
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
func skipped(m Message, r Request, api string) bool {
	return m.Text == "" && len(m.Calls) == 0 && foreign(m, r) && !replays(m, r, api)
}
