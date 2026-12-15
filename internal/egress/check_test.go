package egress

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// httpProxy is an HTTP proxy that answers every request, CONNECT too,
// with status.
func httpProxy(t *testing.T, status int) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	t.Cleanup(s.Close)
	return s.URL
}

// socksNoAuth is a SOCKS5 proxy that turns down every user name and
// password.
func socksNoAuth(t *testing.T) string {
	t.Helper()
	return serve(t, func(c net.Conn) {
		buf := make([]byte, 512)
		if _, err := io.ReadAtLeast(c, buf, 3); err != nil {
			return
		}
		c.Write([]byte{5, 2}) // username/password
		c.Read(buf)
		c.Write([]byte{1, 1}) // refused
	})
}

// serve runs handle on each connection to a new local listener.
func serve(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				handle(c)
			}()
		}
	}()
	return l.Addr().String()
}

// closedPort is a local address nothing listens at.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestCheck(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	t.Cleanup(target.Close)
	silent := serve(t, func(c net.Conn) { io.Copy(io.Discard, c) })
	// automan.test resolves nowhere: only a proxy can answer for it.
	for _, c := range []struct {
		name, raw, target string
		mode              Mode
		want              Problem
	}{
		{"direct, any answer", "", target.URL, Off, Reached},
		{"through the proxy", httpProxy(t, http.StatusNoContent), "http://automan.test/", Custom, Reached},
		{"http proxy wants a password", httpProxy(t, http.StatusProxyAuthRequired), "https://automan.test/", Custom, ProxyAuth},
		{"http proxy without CONNECT", httpProxy(t, http.StatusProxyAuthRequired), "http://automan.test/", Custom, ProxyAuth},
		{"http proxy cannot reach", httpProxy(t, http.StatusBadGateway), "https://automan.test/", Custom, Unreachable},
		{"http proxy not listening", "http://" + closedPort(t), "https://automan.test/", Custom, ProxyRefused},
		{"socks5 not listening", "socks5://" + closedPort(t), "https://automan.test/", Custom, ProxyRefused},
		{"socks5 turns the password down", "socks5://u:p@" + socksNoAuth(t), "https://automan.test/", Custom, ProxyAuth},
		{"proxy host unknown", "http://proxy.invalid:8080", "https://automan.test/", Custom, ProxyNotFound},
		{"proxy never answers", "socks5://" + silent, "https://automan.test/", Custom, TimedOut},
		{"invalid proxy", "ftp://127.0.0.1", "https://automan.test/", Custom, Failed},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			if got := Check(ctx, c.mode, c.raw, c.target); got.Problem != c.want {
				t.Errorf("Check = %d (%v), want %d", got.Problem, got.Err, c.want)
			}
		})
	}
}
