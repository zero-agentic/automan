package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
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
		var ae *ai.APIError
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
		ae := &ai.APIError{Kind: kindOf(resp.StatusCode, msg), Status: resp.StatusCode, Message: msg}
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			ae.RetryAfter = time.Duration(s) * time.Second
		}
		return nil, resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, ae
	}
	return data, false, nil
}

// postWithoutPictures sends a request with post; if the service refuses it
// as it carried pictures, for a model whose inputs are unknown (likely one
// that takes no images: the screens' text will do), it sends it again
// without them, and learns that the model reads none when that works.
func postWithoutPictures[T any](r request, post func(request) (*T, bool, error)) (*T, error) {
	resp, pictures, err := post(r)
	var ae *ai.APIError
	if pictures && len(r.Model.Input) == 0 && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && !toolsRefused(ae.Message) {
		again := r
		again.noImages = true
		if resp, _, err = post(again); err == nil {
			r.Learned.SetNoImages(r.Model)
		}
	}
	return resp, err
}

// usageOf is a Usage with its total.
func usageOf(input, output, cacheRead, cacheWrite int64) ai.Usage {
	return ai.Usage{Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite,
		TotalTokens: input + output + cacheRead + cacheWrite}
}
