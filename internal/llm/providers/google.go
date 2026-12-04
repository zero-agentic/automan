package providers

import (
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

var google = Service{
	ID: "gemini", Name: "Google Gemini", API: llm.APIOpenAICompletions, BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai",
	suggest: []string{"gemini-4-hydrogen", "gemini-4-carbon"},
	models:  googleModels,
}

// geminiRise is when Gemini 4 Carbon and Argon cost twice as much.
var geminiRise = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
