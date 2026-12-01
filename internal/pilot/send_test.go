package pilot

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

// The messages of a send are the person's text, if any, after the results
// of the calls; a send that adds nothing before it is the same request.

// clearedAt are the indexes of the cleared messages.
func clearedAt(msgs []lmMessage) (out []int) {
	for i, m := range msgs {
		if m.Cleared {
			out = append(out, i)
		}
	}
	return out
}

// toolRuns are n turns, each an answer, one result of the sizes given (the
// last repeats) and the end of the send.
func toolRuns(api string, sizes ...int) []lmMessage {
	var msgs []lmMessage
	for i, n := range sizes {
		msgs = append(msgs, lmMessage{Role: lmRoleAssistant, API: api},
			toolMsg(string(rune('a'+i)), strings.Repeat("x", n)), lmMessage{Role: lmRoleUser})
	}
	return msgs
}

// The old results go once the conversation is over keepChars, not at it,
// and what goes stays gone.
func TestClearOldBoundary(t *testing.T) {
	custom := llm.Model{Provider: llm.Anthropic, Name: "glm-5", BaseURL: "http://example.invalid"}
	for _, tc := range []struct {
		name  string
		model llm.Model
		api   string
	}{
		{"messages", custom, apiMessages},
		{"chat", llm.Model{Provider: llm.OpenAI, Name: "m"}, apiChat},
		{"responses", llm.Model{Provider: llm.OpenAI, Name: "m"}, apiResponses},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := toolRuns(tc.api, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000)
			lmClearOld(tc.model, at, false)
			if got := clearedAt(at); len(got) != 0 {
				t.Fatalf("at keepChars: %v", got)
			}
			over := toolRuns(tc.api, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_001)
			lmClearOld(tc.model, over, false)
			// The last keepResults stay: the results at 1, 4, 7 and 10 go.
			if got := clearedAt(over); !slices.Equal(got, []int{1, 4, 7}) {
				t.Fatalf("over keepChars: %v", got)
			}
			// Nothing is computed anew: the same call changes nothing, and
			// with the result that made it too big gone, nothing is taken
			// back.
			again := slices.Clone(over)
			lmClearOld(tc.model, again, false)
			if !slices.EqualFunc(again, over, func(a, b lmMessage) bool { return a.Cleared == b.Cleared }) {
				t.Fatal("a second call changed the flags")
			}
			over[22].Text = "short"
			lmClearOld(tc.model, over, false)
			if got := clearedAt(over); !slices.Equal(got, []int{1, 4, 7}) {
				t.Fatalf("a flag was taken back: %v", got)
			}
		})
	}
	// The services that clear old results themselves are left alone.
	for _, m := range []llm.Model{
		{Provider: llm.Anthropic, Name: "claude-opus-5-5"},
		{Provider: llm.Anthropic, Name: "claude-opus-5-5", BaseURL: "http://example.invalid"},
	} {
		msgs := toolRuns(apiMessages, 90_000, 90_000, 90_000, 90_000, 90_000, 90_000, 90_000)
		lmClearOld(m, msgs, false)
		if got := clearedAt(msgs); len(got) != 0 {
			t.Errorf("%+v: %v", m, got)
		}
	}
}

// A turn whose results straddle the cut keeps the message with its
// pictures, which the cleared results of the turn still have.
func TestClearOldStraddle(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	var msgs []lmMessage
	add := func(results ...lmMessage) {
		msgs = append(msgs, lmMessage{Role: lmRoleAssistant, API: apiChat})
		msgs = append(msgs, results...)
		msgs = append(msgs, lmMessage{Role: lmRoleUser})
	}
	add(toolMsg("1", big, jpg))
	add(toolMsg("2", big, jpg), toolMsg("2b", big)) // the pair
	for _, id := range []string{"3", "4", "5", "6"} {
		add(toolMsg(id, big, jpg))
	}
	// 7 results; the cut is the 3rd, 2b: the first two results go, with the
	// message that carried the first one's picture, and 2b stays, with the
	// message of its turn, which still has the picture of 2.
	lmClearOld(llm.Model{Provider: llm.OpenAI, Name: "m"}, msgs, false)
	if got := clearedAt(msgs); !slices.Equal(got, []int{1, 2, 4}) {
		t.Fatalf("cleared %v", got)
	}
	sent, _ := chatMessages(lmRequest{Messages: msgs})
	at := func(i int) string { b, _ := json.Marshal(sent[i]); return string(b) }
	if !strings.Contains(at(3), cleared) || strings.Contains(at(3), "image_url") {
		t.Errorf("the message of the first turn: %s", at(3))
	}
	if !strings.Contains(at(7), "image_url") {
		t.Errorf("the message of the pair lost its picture: %s", at(7))
	}
}

// Pictures that no request sends again leave memory; their number stays.
func TestClearOldForgetsPictures(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	var msgs []lmMessage
	for _, id := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		msgs = append(msgs, lmMessage{Role: lmRoleAssistant, API: apiChat}, toolMsg(id, big, jpg), lmMessage{Role: lmRoleUser})
	}
	lmClearOld(llm.Model{Provider: llm.OpenAI, Name: "m"}, msgs, false)
	for i, m := range msgs {
		switch {
		case m.Role == lmRoleTool && m.Cleared && (len(m.Images) != 1 || m.Images[0].Data != nil || m.Images[0].MIME != "image/jpeg"):
			t.Errorf("result %d: %+v", i, m.Images)
		case m.Role == lmRoleTool && !m.Cleared && m.Images[0].Data == nil:
			t.Errorf("result %d lost its picture", i)
		}
	}
}

// A service that refuses pictures: what was sent with them stays as text
// with a note, and nothing after it has a note.
func TestDropImages(t *testing.T) {
	msgs := []lmMessage{
		{Role: lmRoleUser, Text: "The task", Images: []lmImage{png}},
		{Role: lmRoleAssistant, API: apiChat},
		toolMsg("1", "settled", jpg), {Role: lmRoleUser},
		{Role: lmRoleAssistant, API: apiChat},
		toolMsg("2", "settled"), {Role: lmRoleUser, Text: "Go on."},
	}
	lmDropImages(msgs)
	if got := []bool{msgs[0].Dropped, msgs[3].Dropped, msgs[6].Dropped}; !slices.Equal(got, []bool{true, true, false}) {
		t.Fatalf("dropped %v", got)
	}
	sent, pictures := chatMessages(lmRequest{Messages: msgs, NoImages: true})
	if pictures {
		t.Error("pictures after a drop")
	}
	b, _ := json.Marshal(sent)
	for _, want := range []string{`"The task\n[The pictures could not be sent: this model takes no images.]"`,
		`"[The screenshot could not be sent: this model takes no images.]"`, `"content":"Go on."`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
	if strings.Contains(string(b), "image_url") {
		t.Errorf("a picture: %s", b)
	}
}

// A message of the model's without the API's blocks is sent from its text
// and calls.
func TestAssistantWithoutRaw(t *testing.T) {
	m := lmMessage{Role: lmRoleAssistant, Text: "Looking.", Calls: []lmCall{{ID: "c1", Name: "phone_tap", Args: map[string]any{"ref": 3}}}}
	for name, got := range map[string]any{"messages": anAssistant(m), "chat": chatAssistant(m), "responses": responsesAssistant(m)} {
		b, err := marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Looking.", "c1", "phone_tap"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s: no %q in %s", name, want, b)
			}
		}
	}
	if b, _ := marshal(chatAssistant(m)); !strings.Contains(string(b), `\"ref\":3`) {
		t.Errorf("chat arguments: %s", b)
	}
}

// What the model wrote reads back from its message: its text, its calls
// and its blocks as sent.
func TestOpenAIMessageRoundTrip(t *testing.T) {
	raw := json.RawMessage(`{"role":"assistant","content":"a <b>","tool_calls":[{"id":"c1","type":"function","function":{"name":"x","arguments":"{}"}}]}`)
	sent, _ := chatMessages(lmRequest{Messages: []lmMessage{{Role: lmRoleUser, Text: "hi"}, {Role: lmRoleAssistant, Raw: raw, API: apiChat}}})
	b, err := marshal(sent[2])
	if err != nil || string(b) != string(raw) {
		t.Fatalf("%s, %v", b, err)
	}
}
