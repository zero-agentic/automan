package llm

import "testing"

func TestNormalize(t *testing.T) {
	m := Model{Service: " openai-compatible ", Name: " m ", BaseURL: "https://x/v1/ "}.Normalize()
	if m.Provider != OpenAI || m.Name != "m" || m.BaseURL != "https://x/v1" {
		t.Fatalf("%+v", m)
	}
	if m := (Model{}).Normalize(); m.Provider != Anthropic || m.Name != DefaultModel {
		t.Fatalf("%+v", m)
	}
}

// What the models of one service share is what usage and the APIs a
// service uses are kept by: normalizing twice changes nothing.
func TestNormalizeIsStable(t *testing.T) {
	for _, m := range []Model{{}, {Service: "deepseek"}, {Service: CustomOpenAI, Name: "x", BaseURL: "https://a/b/"}} {
		once := m.Normalize()
		if twice := once.Normalize(); twice != once {
			t.Errorf("%+v then %+v", once, twice)
		}
	}
}
