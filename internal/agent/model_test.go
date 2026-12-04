package agent

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/llm/providers"
)

// A model set from another goroutine while a request is in flight takes
// effect at the next request, with its key, for the later Runs too; each
// turn's usage comes with the model it went to.
func TestSetModelTakesEffectAtTheNextRequest(t *testing.T) {
	opus := llm.Model{Provider: providers.Anthropic, API: llm.APIAnthropicMessages, ID: "claude-opus-5-5"}
	kimi := llm.Model{Provider: providers.CustomOpenAI, API: llm.APIOpenAICompletions, ID: "kimi-k2"}
	var keys atomic.Int32
	var a *Agent
	set := func() {
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.SetModel(kimi, "key-kimi")
		}()
		wg.Wait()
	}
	s := newScript(call(cl("1", "a")).with(set).tokens(10), say("x").tokens(20), say("y"))
	a = newAgent(s, Config{Model: opus, Tools: []Tool{tool("a", nil)}, Key: func(context.Context) (string, error) {
		keys.Add(1)
		return "key-opus", nil
	}})
	var turns []llm.Model
	a.Subscribe(func(e Event) {
		if te, ok := e.(TurnEnd); ok {
			turns = append(turns, te.Model)
		}
	})
	a.Run(context.Background(), task("t"))
	a.Run(context.Background(), Message{Kind: KindResume, Message: llm.UserText("again")})
	reqs := s.requests()
	got := func(i int) string { return reqs[i].Model.ID + " " + reqs[i].APIKey }
	equal(t, "requests", []string{got(0), got(1), got(2)},
		[]string{"claude-opus-5-5 key-opus", "kimi-k2 key-kimi", "kimi-k2 key-kimi"})
	if keys.Load() != 1 {
		t.Errorf("Key called %d times", keys.Load())
	}
	if !reflect.DeepEqual(turns, []llm.Model{opus, kimi, kimi}) {
		t.Errorf("turns priced with %v", turns)
	}
	if !reflect.DeepEqual(a.Model(), kimi) {
		t.Errorf("Model = %v", a.Model())
	}
}
