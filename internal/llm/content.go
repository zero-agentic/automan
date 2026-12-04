// Ported from pi's packages/ai/src/types.ts (TextContent, ThinkingContent,
// ImageContent, ToolCall), with the JSON dispatch on "type" of golder's
// internal/agentcore/content.go. See LICENSE-pi and LICENSE-golder.

package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Content is a block of a message: TextContent, ThinkingContent,
// ImageContent, ToolCall or OpaqueContent. Blocks are values, so a copy of a
// message is a copy of its blocks.
type Content interface{ isContent() }

// TextContent is text.
type TextContent struct {
	Text string `json:"text"`
	// TextSignature is the API's own data of the text: the Responses API's
	// message item id and phase ({"v":1,"id":…,"phase":…}).
	TextSignature string `json:"textSignature,omitempty"`
}

// ThinkingContent is the model's reasoning.
type ThinkingContent struct {
	Thinking string `json:"thinking"`
	// ThinkingSignature is what the API needs to take the reasoning back:
	// the Messages API's signature (or the data of redacted thinking), the
	// name of Chat Completions' reasoning field, the Responses API's
	// reasoning item.
	ThinkingSignature string `json:"thinkingSignature,omitempty"`
	// Redacted is thinking the safety filters hid: ThinkingSignature holds
	// it, encrypted.
	Redacted bool `json:"redacted,omitempty"`
}

// ImageContent is a picture: its bytes and their type; empty is a JPEG.
type ImageContent struct {
	Data     []byte `json:"data"`
	MimeType string `json:"mimeType,omitempty"`
}

// ToolCall is a call of a tool by the model.
type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
	// ThoughtSignature is what Gemini adds to the call and wants back as
	// it was: Chat Completions' extra_content.
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
	// ArgumentsError says why the arguments could not be read; the call
	// then goes back to the model as an error.
	ArgumentsError string `json:"argumentsError,omitempty"`
}

// OpaqueContent is a block only the API that wrote it reads back: the
// Messages API's fallback block, where another model took over.
type OpaqueContent struct {
	JSON json.RawMessage `json:"json"`
}

func (TextContent) isContent()     {}
func (ThinkingContent) isContent() {}
func (ImageContent) isContent()    {}
func (ToolCall) isContent()        {}
func (OpaqueContent) isContent()   {}

// The type of each block in JSON.
const (
	contentText     = "text"
	contentThinking = "thinking"
	contentImage    = "image"
	contentToolCall = "toolCall"
	contentOpaque   = "opaque"
)

// Contents is a list of blocks in JSON: each an object with its "type".
type Contents []Content

func (cs Contents) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('[')
	for i, c := range cs {
		if i > 0 {
			b.WriteByte(',')
		}
		var typ string
		switch c.(type) {
		case TextContent:
			typ = contentText
		case ThinkingContent:
			typ = contentThinking
		case ImageContent:
			typ = contentImage
		case ToolCall:
			typ = contentToolCall
		case OpaqueContent:
			typ = contentOpaque
		default:
			return nil, fmt.Errorf("llm: a block of type %T", c)
		}
		body, err := Marshal(c)
		if err != nil {
			return nil, err
		}
		b.WriteString(`{"type":"` + typ + `"`)
		if len(body) > 2 {
			b.WriteByte(',')
			b.Write(body[1:])
		} else {
			b.WriteByte('}')
		}
	}
	b.WriteByte(']')
	return b.Bytes(), nil
}

func (cs *Contents) UnmarshalJSON(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}
	out := make(Contents, 0, len(raws))
	for i, raw := range raws {
		var probe struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}
		var c Content
		var err error
		switch probe.Type {
		case contentText:
			c, err = decodeBlock[TextContent](raw)
		case contentThinking:
			c, err = decodeBlock[ThinkingContent](raw)
		case contentImage:
			c, err = decodeBlock[ImageContent](raw)
		case contentToolCall:
			c, err = decodeBlock[ToolCall](raw)
		case contentOpaque:
			c, err = decodeBlock[OpaqueContent](raw)
		default:
			return fmt.Errorf("block %d: unknown type %q", i, probe.Type)
		}
		if err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}
		out = append(out, c)
	}
	*cs = out
	return nil
}

func decodeBlock[T Content](raw json.RawMessage) (Content, error) {
	var c T
	err := json.Unmarshal(raw, &c)
	return c, err
}

// textOf joins the text blocks of content, a line between two.
func textOf(content []Content) string {
	var texts []string
	for _, c := range content {
		if t, ok := c.(TextContent); ok {
			texts = append(texts, t.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// imagesOf are the pictures of content.
func imagesOf(content []Content) []ImageContent {
	var out []ImageContent
	for _, c := range content {
		if im, ok := c.(ImageContent); ok {
			out = append(out, im)
		}
	}
	return out
}

// withText is content of the pictures, then the text when there is one:
// the order a message of the person's has.
func withText(text string, images []ImageContent) []Content {
	var out []Content
	for _, im := range images {
		out = append(out, im)
	}
	if text != "" {
		out = append(out, TextContent{Text: text})
	}
	return out
}

// textFirst is content of the text, when there is one, then the pictures:
// the order of a tool's result.
func textFirst(text string, images []ImageContent) []Content {
	var out []Content
	if text != "" {
		out = append(out, TextContent{Text: text})
	}
	for _, im := range images {
		out = append(out, im)
	}
	return out
}

// Marshal is v in JSON, with <, > and & as they are: screens are full of
// them, and escaped they only cost tokens.
func Marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
