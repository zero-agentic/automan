package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// idleTimeout is how long a request waits for the next byte of its answer.
var idleTimeout = 2 * time.Minute

// errIdle cuts off a request whose answer stopped coming.
var errIdle = errors.New("the API sent nothing for too long")

// openStream sends a request's body to an API and returns the answer's
// stream of events, trying twice more after a rate limit, a server's error
// or a connection that failed before the answer began. The stream fails
// when no byte of it comes for idleTimeout.
func openStream(ctx context.Context, hc *http.Client, url string, header http.Header, body []byte) (io.ReadCloser, error) {
	wait := time.Second
	for try := 0; ; try++ {
		rc, retry, err := openOnce(ctx, hc, url, header, body)
		if err == nil || !retry || try == 2 {
			return rc, err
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

// openOnce sends one request, and reports whether a failure is worth
// trying again. A 2xx answer must be a stream of events.
func openOnce(parent context.Context, hc *http.Client, url string, header http.Header, body []byte) (io.ReadCloser, bool, error) {
	ctx, cancel := context.WithCancelCause(parent)
	idle := time.AfterFunc(idleTimeout, func() { cancel(errIdle) })
	fail := func(retry bool, err error) (io.ReadCloser, bool, error) {
		idle.Stop()
		cancel(nil)
		return nil, retry, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fail(false, err)
	}
	req.Header = header.Clone()
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		if parent.Err() != nil {
			return fail(false, parent.Err())
		}
		return fail(true, unreachable(ctx, err))
	}
	if resp.StatusCode/100 != 2 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		return fail(resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, answerError(resp, data))
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "text/event-stream" {
		resp.Body.Close()
		return fail(false, &ai.APIError{Kind: ai.ErrBadAnswer, Message: "the API answered without a stream of events"})
	}
	return &streamBody{parent: parent, ctx: ctx, body: resp.Body, idle: idle, cancel: cancel}, false, nil
}

// answerError is the error of a non-2xx answer whose body is data.
func answerError(resp *http.Response, data []byte) error {
	msg := errorMessage(data)
	ae := &ai.APIError{Kind: kindOf(resp.StatusCode, msg), Status: resp.StatusCode, Message: msg}
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
		ae.RetryAfter = time.Duration(s) * time.Second
	}
	return ae
}

// unreachable is err, a failure to reach the service or to read its
// answer, as an ErrUnreachable.
func unreachable(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), errIdle) {
		err = errIdle
	}
	return &ai.APIError{Kind: ai.ErrUnreachable, Message: err.Error()}
}

// streamBody is an answer's body that keeps its request alive while bytes
// come.
type streamBody struct {
	parent, ctx context.Context
	body        io.ReadCloser
	idle        *time.Timer
	cancel      context.CancelCauseFunc
	once        sync.Once
}

func (b *streamBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	if n > 0 {
		b.idle.Reset(idleTimeout)
	}
	switch {
	case err == nil, errors.Is(err, io.EOF):
		return n, err
	case b.parent.Err() != nil:
		return n, b.parent.Err()
	}
	return n, unreachable(b.ctx, err)
}

func (b *streamBody) Close() error {
	b.once.Do(func() {
		b.idle.Stop()
		b.body.Close()
		b.cancel(nil)
	})
	return nil
}

// requestOnce sends one request whose answer is JSON (ListModels).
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
		return nil, resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, answerError(resp, data)
	}
	return data, false, nil
}

// openWithoutPictures opens a request with open; if the service refuses it
// as it carried pictures, for a model whose inputs are unknown (likely one
// that takes no images: the screens' text will do), it opens it again
// without them, and learns that the model reads none when that works. A
// conversation the model could not read for its length is not about
// pictures.
func openWithoutPictures(r request, open func(request) (io.ReadCloser, bool, error)) (io.ReadCloser, error) {
	rc, pictures, err := open(r)
	var ae *ai.APIError
	if pictures && len(r.Model.Input) == 0 && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && ae.Kind != ai.ErrOverflow &&
		!toolsRefused(ae.Message) {
		again := r
		again.noImages = true
		if rc, _, err = open(again); err == nil {
			r.Learned.SetNoImages(r.Model)
		}
	}
	return rc, err
}

// usageOf is a Usage with its total.
func usageOf(input, output, cacheRead, cacheWrite int64) ai.Usage {
	return ai.Usage{Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite,
		TotalTokens: input + output + cacheRead + cacheWrite}
}
