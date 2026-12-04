package llm

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Every kind of block comes back from its JSON as it was, signatures and
// non-ASCII text byte for byte.
func TestContentsRoundTrip(t *testing.T) {
	in := Contents{
		ThinkingContent{Thinking: "a < b && 😀", ThinkingSignature: "EqQBCkYI+/=="},
		ThinkingContent{Thinking: "[Reasoning redacted]", ThinkingSignature: "ZGF0YQ==", Redacted: true},
		TextContent{Text: "x<y & ok", TextSignature: `{"v":1,"id":"msg_1","phase":"final_answer"}`},
		ImageContent{Data: []byte{0xff, 0xd8}, MimeType: "image/jpeg"},
		ToolCall{ID: "c1", Name: "phone_tap", Arguments: map[string]any{"ref": 3.0}, ThoughtSignature: `{"google":{}}`},
		ToolCall{ID: "c2", Name: "x", ArgumentsError: "not JSON"},
		OpaqueContent{JSON: json.RawMessage(`{"type":"fallback","from":"m"}`)},
	}
	b, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"text":"x<y & ok"`) {
		t.Errorf("text escaped: %s", b)
	}
	var out Contents
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, in) {
		t.Errorf("got %#v\nwant %#v", out, in)
	}
	if err := json.Unmarshal([]byte(`[{"type":"audio"}]`), &out); err == nil {
		t.Error("a block of an unknown type read")
	}
}
