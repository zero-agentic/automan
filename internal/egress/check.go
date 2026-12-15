package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Problem is why a request did not get through.
type Problem int

const (
	Reached       Problem = iota
	ProxyRefused          // nothing answers at the proxy's address
	ProxyAuth             // the proxy refused the user name or password
	ProxyNotFound         // the proxy's host name does not resolve
	TimedOut
	Unreachable // the proxy, or this computer without one, could not connect to the target
	Failed      // anything else: Result.Err says what
)

// Result is how a request to a target went.
type Result struct {
	Took    time.Duration
	Problem Problem
	Err     error
}

// Check sends a HEAD request to target the way m and raw route it, as Set
// would, without changing how other requests leave. Any HTTP answer from
// the target counts as reached.
func Check(ctx context.Context, m Mode, raw, target string) Result {
	r, err := routeOf(m, raw)
	if err != nil {
		return Result{Problem: Failed, Err: err}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = r
	tr.DisableKeepAlives = true
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return Result{Problem: Failed, Err: err}
	}
	start := time.Now()
	resp, err := c.Do(req)
	took := time.Since(start)
	if err != nil {
		return Result{Took: took, Problem: problemOf(err), Err: err}
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusProxyAuthRequired {
		return Result{Took: took, Problem: ProxyAuth, Err: errors.New(resp.Status)}
	}
	return Result{Took: took}
}

// problemOf sorts the error of a request: http.Transport reports a proxy
// it could not reach as a "proxyconnect" error, its SOCKS5 dialer as a
// "socks connect" one, and a CONNECT the proxy refused by the status's
// words alone.
func problemOf(err error) Problem {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return TimedOut
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err.Error() == http.StatusText(http.StatusProxyAuthRequired) {
		return ProxyAuth
	}
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "proxyconnect" && op.Op != "socks connect" {
		return Unreachable
	}
	var dns *net.DNSError
	var dial *net.OpError
	switch msg := op.Err.Error(); {
	case errors.As(op.Err, &dns):
		return ProxyNotFound
	case errors.As(op.Err, &dial) && dial.Op == "dial":
		return ProxyRefused
	case strings.Contains(msg, "authentication"):
		return ProxyAuth
	}
	return Unreachable
}
