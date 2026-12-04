package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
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
		var ae *APIError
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
		ae := &APIError{Kind: kindOf(resp.StatusCode, msg), Status: resp.StatusCode, Message: msg}
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			ae.RetryAfter = time.Duration(s) * time.Second
		}
		return nil, resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, ae
	}
	return data, false, nil
}

// marshal is v in JSON, with <, > and & as they are: screens are full of
// them, and escaped they only cost tokens.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// errorMessage is the message of an error's body: error.message, or the
// start of the body.
func errorMessage(data []byte) string {
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && len(e.Error) > 0 {
		var m struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(e.Error, &m) == nil && m.Message != "" {
			return m.Message
		}
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return s
		}
	}
	s := strings.TrimSpace(string(data))
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// postWithoutPictures sends a request with post; if the service refuses it
// as it carried pictures (likely a model that takes no images: the
// screens' text will do), it sends it again without them. noImages says
// it did.
func postWithoutPictures[T any](r request, post func(request) (*T, bool, error)) (resp *T, noImages bool, err error) {
	resp, pictures, err := post(r)
	var ae *APIError
	if pictures && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && !toolsRefused(ae.Message) {
		again := r
		again.Messages = slices.Clone(r.Messages)
		DropImages(again.Messages)
		again.NoImages = true
		resp, _, err = post(again)
		return resp, true, err
	}
	return resp, false, err
}
