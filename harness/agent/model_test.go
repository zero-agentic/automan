package agent

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// A model set from another goroutine while a request is in flight takes
// effect at the next request, with its key, for the later Runs too; each
// turn's usage comes with the model it went to.
func TestSetModelTakesEffectAtTheNextRequest(t *testing.T) {
	opus := ai.Model{Provider: providers.Anthropic, API: ai.APIAnthropicMessages, ID: "claude-opus-5-5"}
	kimi := ai.Model{Provider: providers.CustomOpenAI, API: ai.APIOpenAICompletions, ID: "kimi-k2"}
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
	a = newAgent(s, Config{Model: opus, Tools: []AgentTool{tool("a", nil)}, Key: func(context.Context) (string, error) {
		keys.Add(1)
		return "key-opus", nil
	}})
	var turns []ai.Model
	a.Subscribe(func(e Event) {
		if te, ok := e.(TurnEnd); ok {
			turns = append(turns, te.Model)
		}
	})
	a.Run(context.Background(), task("t"))
	a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("again")})
	reqs := s.requests()
	got := func(i int) string { return reqs[i].Model.ID + " " + reqs[i].APIKey }
	equal(t, "requests", []string{got(0), got(1), got(2)},
		[]string{"claude-opus-5-5 key-opus", "kimi-k2 key-kimi", "kimi-k2 key-kimi"})
	if keys.Load() != 1 {
		t.Errorf("Key called %d times", keys.Load())
	}
	if !reflect.DeepEqual(turns, []ai.Model{opus, kimi, kimi}) {
		t.Errorf("turns priced with %v", turns)
	}
	if !reflect.DeepEqual(a.Model(), kimi) {
		t.Errorf("Model = %v", a.Model())
	}
}

// A dropped key, SetModel's too, is asked for again at the next Run.
func TestDropKey(t *testing.T) {
	opus := ai.Model{Provider: providers.Anthropic, API: ai.APIAnthropicMessages, ID: "claude-opus-5-5"}
	var keys atomic.Int32
	s := newScript(say("x"), say("y"))
	a := newAgent(s, Config{Model: opus, Key: func(context.Context) (string, error) {
		return fmt.Sprintf("key-%d", keys.Add(1)), nil
	}})
	a.Run(context.Background(), task("t"))
	a.SetModel(opus, "key-set")
	a.DropKey()
	a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("again")})
	reqs := s.requests()
	equal(t, "keys", []string{reqs[0].APIKey, reqs[1].APIKey}, []string{"key-1", "key-2"})
}
