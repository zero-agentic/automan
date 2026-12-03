package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// listWait bounds ListModels.
const listWait = 30 * time.Second

// ListModels asks the service of m which models it offers, by their IDs,
// sorted: GET /models on an OpenAI-compatible API, GET /v1/models on the
// Messages API. It says nothing of what each model can do. key may be
// empty for a service that needs none.
func ListModels(ctx context.Context, hc *http.Client, m Model, key string) ([]string, error) {
	m = m.Normalize()
	key = strings.TrimSpace(key)
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, listWait)
	defer cancel()
	var url string
	var header http.Header
	if m.Provider == OpenAI {
		base := m.BaseURL
		if base == "" {
			base = DefaultOpenAIURL
		}
		url, header = base+"/models", openAIHeader(key, "", base)
	} else {
		base := m.BaseURL
		if base == "" {
			base = AnthropicURL
		}
		url, header = strings.TrimRight(base, "/")+"/v1/models?limit=1000", anHeader(key, anthropicOfficial(m), nil)
	}
	data, _, err := requestOnce(ctx, hc, http.MethodGet, url, header, nil)
	if err != nil {
		return nil, redact(err, key)
	}
	// Both APIs answer {"data": [{"id": …}]}; Ollama's and LM Studio's
	// OpenAI-compatible servers too.
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("the API's answer is not JSON: %w", err)
	}
	ids := make([]string, 0, len(out.Data))
	for _, d := range out.Data {
		if id := strings.TrimSpace(d.ID); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}
