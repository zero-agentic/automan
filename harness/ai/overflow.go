package ai

import "regexp"

// overflowPatterns are the messages of the services' errors that say the
// conversation outgrew what the model can read.
var overflowPatterns = regexp.MustCompile(`(?i)` + `prompt (?:is )?too long` +
	`|prompt exceeds max length` +
	`|\brequest_too_large\b` +
	`|decoded body exceeds \d+ bytes` +
	`|input is too long for requested model` +
	`|exceeds the context window` +
	`|exceeds (?:the )?(?:model'?s )?maximum context length(?: of [\d,]+ tokens?|\s*\([\d,]+\))` +
	`|context window exceeded` +
	`|input token count.*exceeds the maximum` +
	`|maximum prompt length is \d+` +
	`|reduce the length of the messages` +
	`|maximum context length is \d+ tokens` +
	`|exceeds (?:the )?maximum allowed input length of [\d,]+ tokens?` +
	`|input \(\d+ tokens\) is longer than the model'?s context length \(\d+ tokens\)` +
	`|exceeds the limit of \d+` +
	`|exceeds the available context size` +
	`|greater than the context length` +
	`|context window exceeds limit` +
	`|exceeded model token limit` +
	`|too large for model with \d+ maximum context length` +
	`|prompt has [\d,]+ tokens?, but the configured context size is [\d,]+ tokens?` +
	`|model_context_window_exceeded` +
	`|prompt too long; exceeded (?:max )?context length` +
	`|range of input length should be` +
	`|context[_ ]length[_ ]exceeded` +
	`|too many tokens` +
	`|token limit exceeded`)

// notOverflow are the messages of errors that only look like an overflow:
// rate limits.
var notOverflow = regexp.MustCompile(`(?i)rate limit|too many requests`)

// OverflowMessage reports whether an error's message says the
// conversation outgrew what the model can read.
func OverflowMessage(msg string) bool {
	return !notOverflow.MatchString(msg) && overflowPatterns.MatchString(msg)
}

// IsContextOverflow reports whether m, an answer of a model whose window
// is window tokens (0 unknown), says the conversation outgrew the model:
// an error that says so, an answer whose input is over the window, or one
// cut off at once by an input that fills it.
func IsContextOverflow(m AssistantMessage, window int) bool {
	if m.StopReason == StopReasonError && m.ErrorMessage != "" && OverflowMessage(m.ErrorMessage) {
		return true
	}
	if window <= 0 {
		return false
	}
	input := m.Usage.Input + m.Usage.CacheRead
	switch m.StopReason {
	case StopReasonStop:
		return input > int64(window)
	case StopReasonLength:
		return m.Usage.Output == 0 && float64(input) >= float64(window)*0.99
	}
	return false
}
