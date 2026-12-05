package providers

import (
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

var deepseek = Service{
	ID: "deepseek", Name: "DeepSeek", API: ai.APIOpenAICompletions, BaseURL: "https://api.deepseek.com",
	suggest: []string{"deepseek-flash"},
	models:  deepseekModels,
}

// deepseekPeak reports whether t is in DeepSeek's peak hours: 01:00 to
// 04:00 and 06:00 to 10:00 UTC, Monday to Friday. Chinese public holidays,
// off-peak too, count as peak.
func deepseekPeak(t time.Time) bool {
	t = t.UTC()
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	h := t.Hour()
	return h >= 1 && h < 4 || h >= 6 && h < 10
}
