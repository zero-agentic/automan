package llm

import (
	"encoding/json"
)

// The shapes of a conversation with a model, which the caller keeps: every
// request carries the messages so far (Request), and the model's turn
// comes back to be added to them (Turn).

// Role says who a message is from.
type Role string

const (
	RoleUser      Role = "user"      // the person's, or Automan's own text for the model
	RoleAssistant Role = "assistant" // the model's
	RoleTool      Role = "tool"      // a tool's result, for a call of the model's
)

// The API a model's turn came from (Message.API).
const (
	apiMessages  = "messages"
	apiChat      = "chat"
	apiResponses = "responses"
)

// Tool is a tool the model may call, with its JSON Schema.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
}

// Image is a picture: its bytes and their type; empty is a JPEG.
type Image struct {
	Data []byte
	MIME string
}

// Call is a tool call of the model's. Bad says why its arguments could
// not be read; the call then goes back to the model as an error.
type Call struct {
	ID   string
	Name string
	Args map[string]any
	Bad  string
}

// Message is a message of the conversation.
//
// Every send adds, after the results of the model's calls (a Tool message
// each), a User message: the text Automan or the person wrote, empty when
// there is none. It ends the send: a Tool message's pictures go with the
// User message that follows its run of results, on the APIs that take
// pictures in a message of the person's.
type Message struct {
	Role Role
	Text string
	// Images are the pictures of a User message: those the person shared,
	// sent with its text. For a Tool message they are the result's
	// screenshots.
	Images []Image
	// Calls are the tools an Assistant message called.
	Calls []Call
	// CallID is the call a Tool message answers.
	CallID  string
	IsError bool // Tool
	// Cleared says an old result, or a message with pictures, is sent
	// as cleared: ClearOld sets it, and nothing takes it back. A cleared
	// Tool message keeps its Images: the message after its run may not be
	// cleared and still sends them.
	Cleared bool
	// Dropped says the pictures of a User message (its own, or those of
	// the results before it) were not sent, because the service refused
	// images: DropImages sets it.
	Dropped bool
	// Raw is an Assistant message as the API's request takes it back, in
	// JSON: Messages' blocks, Chat Completions' message, Responses' items.
	// API, Service and Model say which API and model wrote it: a request
	// sends Raw only where that fits (replay.go), and Text and Calls
	// elsewhere.
	Raw     json.RawMessage
	API     string
	Service string // Model.Service
	Model   string // Model.Name
}

// Request is what Send sends: the conversation, and what it needs to
// reach the model.
type Request struct {
	Model    Model
	Key      string
	System   string
	Tools    []Tool
	Messages []Message
	// Session names the conversation to a service that asks for it
	// (x-opencode-session).
	Session string
	// NoImages says the service refused images earlier in this
	// conversation: pictures are not sent.
	NoImages bool
}

// Turn is the model's answer to a request.
type Turn struct {
	// Message is the model's turn, to add to the conversation when its
	// Role is not empty, also when Send returned an error. Its Text is
	// what the model wrote, if anything, and its Calls the tools it
	// called.
	Message Message
	Refused bool
	Tokens  Tokens
	// NoImages says the service refused images in this request, which
	// went again without them: send none from now on, and DropImages the
	// conversation. It is set also when Send returned an error.
	NoImages bool
	// Replace is set when a conversation on Chat Completions moved to the
	// Responses API: it is the conversation from now on, instead of the
	// messages that were sent, and Message follows it.
	Replace []Message
}
