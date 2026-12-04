package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// post sends a request's body to an API and returns the answer's body,
// trying twice more after a rate limit, a server's error or a dropped
// connection.
func post(ctx context.Context, hc *http.Client, url string, header http.Header, body []byte) ([]byte, error) {
	wait := time.Second
	for try := 0; ; try++ {
		data, retry, err := requestOnce(ctx, hc, http.MethodPost, url, header, body)
		if err == nil || !retry || try == 2 {
			return data, err
		}
		var ae *llm.APIError
		if errors.As(err, &ae) && ae.RetryAfter > 0 && ae.RetryAfter <= 30*time.Second {
			wait = ae.RetryAfter
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		wait *= 3
	}
}

// requestOnce sends one request, and reports whether a failure is worth
// trying again.
func requestOnce(ctx context.Context, hc *http.Client, method, url string, header http.Header, body []byte) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, false, err
	}
	req.Header = header.Clone()
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode/100 != 2 {
		msg := errorMessage(data)
		ae := &llm.APIError{Kind: kindOf(resp.StatusCode, msg), Status: resp.StatusCode, Message: msg}
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			ae.RetryAfter = time.Duration(s) * time.Second
		}
		return nil, resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, ae
	}
	return data, false, nil
}

// postWithoutPictures sends a request with post; if the service refuses it
// as it carried pictures (likely a model that takes no images: the
// screens' text will do), it sends it again without them. noImages says
// it did.
func postWithoutPictures[T any](r request, post func(request) (*T, bool, error)) (resp *T, noImages bool, err error) {
	resp, pictures, err := post(r)
	var ae *llm.APIError
	if pictures && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && !toolsRefused(ae.Message) {
		again := r
		again.Messages = slices.Clone(r.Messages)
		llm.DropImages(again.Messages)
		again.NoImages = true
		resp, _, err = post(again)
		return resp, true, err
	}
	return resp, false, err
}

// usageOf is a Usage with its total.
func usageOf(input, output, cacheRead, cacheWrite int64) llm.Usage {
	return llm.Usage{Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite,
		TotalTokens: input + output + cacheRead + cacheWrite}
}
