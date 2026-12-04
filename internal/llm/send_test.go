package llm

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The messages of a send are the person's text, if any, after the results
// of the calls; a send that adds nothing before it is the same request.

// clearedAt are the indexes of the cleared messages.
func clearedAt(msgs []Message) (out []int) {
	for i, m := range msgs {
		if isCleared(m) {
			out = append(out, i)
		}
	}
	return out
}

// toolRuns are n turns, each an answer, one result of the sizes given (the
// last repeats) and the end of the send.
func toolRuns(api API, sizes ...int) []Message {
	var msgs []Message
	for i, n := range sizes {
		msgs = append(msgs, AssistantMessage{API: api},
			toolMsg(string(rune('a'+i)), strings.Repeat("x", n)), UserMessage{})
	}
	return msgs
}

// The old results go once the conversation is over keepChars, not at it,
// and what goes stays gone.
func TestClearOldBoundary(t *testing.T) {
	custom := Model{Provider: Anthropic, Name: "glm-5", BaseURL: "http://example.invalid"}
	for _, tc := range []struct {
		name  string
		model Model
		api   API
	}{
		{"messages", custom, APIAnthropicMessages},
		{"chat", Model{Provider: OpenAI, Name: "m"}, APIOpenAICompletions},
		{"responses", Model{Provider: OpenAI, Name: "m"}, APIOpenAIResponses},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := toolRuns(tc.api, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000)
			ClearOld(tc.model, at, false)
			if got := clearedAt(at); len(got) != 0 {
				t.Fatalf("at keepChars: %v", got)
			}
			over := toolRuns(tc.api, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_000, 20_001)
			ClearOld(tc.model, over, false)
			// The last keepResults stay: the results at 1, 4, 7 and 10 go.
			if got := clearedAt(over); !slices.Equal(got, []int{1, 4, 7}) {
				t.Fatalf("over keepChars: %v", got)
			}
			// Nothing is computed anew: the same call changes nothing, and
			// with the result that made it too big gone, nothing is taken
			// back.
			again := slices.Clone(over)
			ClearOld(tc.model, again, false)
			if !slices.EqualFunc(again, over, func(a, b Message) bool { return isCleared(a) == isCleared(b) }) {
				t.Fatal("a second call changed the flags")
			}
			over[22] = toolMsg("h", "short")
			ClearOld(tc.model, over, false)
			if got := clearedAt(over); !slices.Equal(got, []int{1, 4, 7}) {
				t.Fatalf("a flag was taken back: %v", got)
			}
		})
	}
	// The services that clear old results themselves are left alone.
	for _, m := range []Model{
		{Provider: Anthropic, Name: "claude-opus-5-5"},
		{Provider: Anthropic, Name: "claude-opus-5-5", BaseURL: "http://example.invalid"},
	} {
		msgs := toolRuns(APIAnthropicMessages, 90_000, 90_000, 90_000, 90_000, 90_000, 90_000, 90_000)
		ClearOld(m, msgs, false)
		if got := clearedAt(msgs); len(got) != 0 {
			t.Errorf("%+v: %v", m, got)
		}
	}
}

// A turn whose results straddle the cut keeps the message with its
// pictures, which the cleared results of the turn still have.
func TestClearOldStraddle(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	var msgs []Message
	add := func(results ...Message) {
		msgs = append(msgs, AssistantMessage{API: APIOpenAICompletions})
		msgs = append(msgs, results...)
		msgs = append(msgs, UserMessage{})
	}
	add(toolMsg("1", big, jpg))
	add(toolMsg("2", big, jpg), toolMsg("2b", big)) // the pair
	for _, id := range []string{"3", "4", "5", "6"} {
		add(toolMsg(id, big, jpg))
	}
	// 7 results; the cut is the 3rd, 2b: the first two results go, with the
	// message that carried the first one's picture, and 2b stays, with the
	// message of its turn, which still has the picture of 2.
	ClearOld(Model{Provider: OpenAI, Name: "m"}, msgs, false)
	if got := clearedAt(msgs); !slices.Equal(got, []int{1, 2, 4}) {
		t.Fatalf("cleared %v", got)
	}
	sent, _ := chatMessages(request{Context: Context{Messages: msgs}})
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
	var msgs []Message
	for _, id := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		msgs = append(msgs, AssistantMessage{API: APIOpenAICompletions}, toolMsg(id, big, jpg), UserMessage{})
	}
	ClearOld(Model{Provider: OpenAI, Name: "m"}, msgs, false)
	for i, msg := range msgs {
		m, ok := msg.(ToolResultMessage)
		switch {
		case !ok:
		case m.Cleared && (len(m.Images()) != 1 || m.Images()[0].Data != nil || m.Images()[0].MimeType != "image/jpeg"):
			t.Errorf("result %d: %+v", i, m.Images())
		case !m.Cleared && m.Images()[0].Data == nil:
			t.Errorf("result %d lost its picture", i)
		}
	}
}

// A service that refuses pictures: what was sent with them stays as text
// with a note, and nothing after it has a note.
func TestDropImages(t *testing.T) {
	msgs := []Message{
		UserText("The task", png),
		AssistantMessage{API: APIOpenAICompletions},
		toolMsg("1", "settled", jpg), UserMessage{},
		AssistantMessage{API: APIOpenAICompletions},
		toolMsg("2", "settled"), UserText("Go on."),
	}
	DropImages(msgs)
	dropped := func(i int) bool { return msgs[i].(UserMessage).Dropped }
	if got := []bool{dropped(0), dropped(3), dropped(6)}; !slices.Equal(got, []bool{true, true, false}) {
		t.Fatalf("dropped %v", got)
	}
	sent, pictures := chatMessages(request{Context: Context{Messages: msgs}, Options: Options{NoImages: true}})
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
	m := AssistantMessage{Content: []Content{TextContent{Text: "Looking."}, ToolCall{ID: "c1", Name: "phone_tap", Arguments: map[string]any{"ref": 3}}}}
	for name, got := range map[string]any{"messages": anAssistant(m, false, nil), "chat": chatAssistant(m, false, nil), "responses": responsesAssistant(m, false, nil)} {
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
	if b, _ := marshal(chatAssistant(m, false, nil)); !strings.Contains(string(b), `\"ref\":3`) {
		t.Errorf("chat arguments: %s", b)
	}
}

// What the model wrote reads back from its message: its text, its calls
// and its blocks as sent.
func TestOpenAIMessageRoundTrip(t *testing.T) {
	raw := json.RawMessage(`{"role":"assistant","content":"a <b>","tool_calls":[{"id":"c1","type":"function","function":{"name":"x","arguments":"{}"}}]}`)
	sent, _ := chatMessages(request{Context: Context{Messages: []Message{UserText("hi"), AssistantMessage{Raw: raw, API: APIOpenAICompletions}}}})
	b, err := marshal(sent[2])
	if err != nil || string(b) != string(raw) {
		t.Fatalf("%s, %v", b, err)
	}
}
