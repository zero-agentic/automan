package llm

import (
	"context"
	"iter"
	"testing"
)

// streamsFunc is a ProviderStreams of a function.
type streamsFunc func(Model) iter.Seq[AssistantMessageEvent]

func (f streamsFunc) Stream(_ context.Context, m Model, _ Context, _ Options) iter.Seq[AssistantMessageEvent] {
	return f(m)
}

// answering is a provider whose every model answers text.
func answering(id, text string) *Provider {
	return CreateProvider(CreateProviderOptions{ID: id, API: streamsFunc(func(m Model) iter.Seq[AssistantMessageEvent] {
		return EventsOf(context.Background(), Answer{Message: AssistantMessage{Content: Contents{TextContent{Text: text}}}}, nil)
	})})
}

// A request goes to the provider of its model; a model that names none
// goes to the first.
func TestModelsStreamThroughTheProvider(t *testing.T) {
	ms := CreateModels(answering("a", "from a"), answering("b", "from b"))
	for service, want := range map[string]string{"a": "from a", "b": "from b", "": "from a"} {
		msg, err := ms.Complete(context.Background(), Model{Service: service}, Context{}, Options{})
		if err != nil || msg.Text() != want {
			t.Errorf("%q: %q, %v", service, msg.Text(), err)
		}
	}
	ms.SetProvider(answering("b", "from the new b"))
	ms.DeleteProvider("a")
	if msg, _ := ms.Complete(context.Background(), Model{Service: "b"}, Context{}, Options{}); msg.Text() != "from the new b" {
		t.Errorf("after SetProvider: %q", msg.Text())
	}
	if _, err := ms.Complete(context.Background(), Model{Service: "a"}, Context{}, Options{}); err == nil {
		t.Error("a deleted provider answered")
	}
}
