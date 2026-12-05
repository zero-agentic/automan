package ai

import "strings"

// Model is a model of a provider, with what is known of it.
type Model struct {
	// ID is the model's name at its provider.
	ID string
	// Name is how people read it; empty is ID.
	Name string
	// API is the API the model is reached through.
	API API
	// Provider is the id of the model's provider (Provider.ID).
	Provider string
	// BaseURL is the API's address. For the Messages API it is what
	// ANTHROPIC_BASE_URL is to Claude Code (the path ends before
	// /v1/messages), empty for Anthropic's own; for the OpenAI APIs, the
	// address that /chat/completions or /responses is added to.
	BaseURL string
	// Reasoning says the model thinks before it answers.
	Reasoning bool
	// ThinkingLevelMap is what the API is sent for each thinking level.
	ThinkingLevelMap ThinkingLevelMap
	// Input are what the model reads: "text", and "image" when it reads
	// pictures. Empty is unknown.
	Input []string
	// Cost is what the model costs; nil is unknown.
	Cost *ModelCost
	// ContextWindow and MaxTokens are the tokens the model reads and
	// writes at most; 0 is unknown.
	ContextWindow int
	MaxTokens     int
	// CompletionsCompat, MessagesCompat and ResponsesCompat change how
	// Chat Completions, the Messages API and the Responses API are spoken
	// to the model.
	CompletionsCompat *OpenAICompletionsCompat
	MessagesCompat    *AnthropicMessagesCompat
	ResponsesCompat   *OpenAIResponsesCompat
}

// The inputs of Model.Input.
const (
	InputText  = "text"
	InputImage = "image"
)

// Label is the model as people read it.
func (m Model) Label() string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

// OpenAICompletionsCompat is what a model needs of Chat Completions beyond
// the API. A nil field is detected from the provider and address.
type OpenAICompletionsCompat struct {
	// RequiresReasoningContentOnAssistantMessages: every turn of a
	// reasoning model sent back has reasoning_content, empty when there
	// is none.
	RequiresReasoningContentOnAssistantMessages *bool
	// SupportsReasoningEffort: the request may carry reasoning_effort.
	SupportsReasoningEffort *bool
	// SupportsUsageInStreaming: the request may ask for the usage at the
	// end of the stream (stream_options.include_usage).
	SupportsUsageInStreaming *bool
	// ThinkingFormat is how a request sets the thinking level: "openai"
	// (reasoning_effort), "deepseek" (thinking.type), "zai", "qwen",
	// "openrouter" (reasoning.effort).
	ThinkingFormat string
}

// AnthropicMessagesCompat is what a model needs of the Messages API beyond
// the API.
type AnthropicMessagesCompat struct {
	// ForceAdaptiveThinking: thinking is {type: "adaptive"} with
	// output_config.effort.
	ForceAdaptiveThinking bool
	// SupportsMidConvoEffort: the effort may change within a conversation
	// without losing the cache.
	SupportsMidConvoEffort bool
}

// OpenAIResponsesCompat is what a model needs of the Responses API beyond
// the API.
type OpenAIResponsesCompat struct {
	// SupportsMidConvoEffort: the effort may change within a conversation
	// without losing the cache, as configuration_update items.
	SupportsMidConvoEffort bool
}

// AnthropicURL is the address of Anthropic's own API; tests change it.
var AnthropicURL = "https://api.anthropic.com"

// AnthropicOfficial reports whether m is at Anthropic's own address.
func AnthropicOfficial(m Model) bool {
	return m.BaseURL == "" || m.BaseURL == strings.TrimRight(AnthropicURL, "/")
}
