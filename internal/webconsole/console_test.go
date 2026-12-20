package webconsole

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/tailnet"
)

const (
	host = "mac.tail1234.ts.net"
	// self is this computer's tailnet address.
	self = "100.64.0.1"
)

// at is r as it reached the console at local.
func at(r *http.Request, local string) *http.Request {
	la := &net.TCPAddr{IP: net.ParseIP(local), Port: 7466}
	return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, la))
}

// testStatus is a tailnet: this computer and the owner's phone (user 1),
// another person's phone (user 2), and a tagged server the owner tagged.
func testStatus() tailnet.Status {
	dev := func(id string, user int64, addr string, tags ...string) tailnet.Device {
		return tailnet.Device{ID: id, Name: id, UserID: user, Tags: tags, Addrs: []netip.Addr{netip.MustParseAddr(addr)}}
	}
	return tailnet.Status{
		State:       tailnet.Running,
		Self:        tailnet.Device{ID: "mac", Name: "mac", DNSName: host, UserID: 1, Login: "owner@example.com", Addrs: []netip.Addr{netip.MustParseAddr("100.64.0.1")}},
		CertDomains: []string{host},
		Peers: []tailnet.Device{
			dev("phone", 1, "100.64.0.2"),
			dev("friend", 2, "100.64.0.3"),
			dev("server", 1, "100.64.0.4", "tag:server"),
		},
	}
}

func TestJudge(t *testing.T) {
	st := testStatus()
	for addr, want := range map[string]Refusal{
		"100.64.0.2":         "",
		"::ffff:100.64.0.2":  "",
		"100.64.0.3":         RefusedOtherUser,
		"100.64.0.4":         RefusedTagged,
		"100.64.0.1":         "",
		"100.64.0.9":         RefusedUnknown,
		"127.0.0.1":          RefusedUnknown,
		"fd7a:115c:a1e0::99": RefusedUnknown,
	} {
		if v := judge(st, netip.MustParseAddr(addr).Unmap()); v.Refused != want {
			t.Errorf("%s: %q, want %q", addr, v.Refused, want)
		}
	}
	tagged := testStatus()
	tagged.Self.Tags = []string{"tag:mac"}
	off := testStatus()
	off.State = tailnet.Stopped
	for name, st := range map[string]tailnet.Status{"tagged": tagged, "off": off} {
		if v := judge(st, netip.MustParseAddr("100.64.0.2")); v.Refused != RefusedNoOwner {
			t.Errorf("%s computer: %q", name, v.Refused)
		}
	}
}

// A device that just joined has Tailscale read again, at most every
// missEvery for its address.
func TestIdentityMiss(t *testing.T) {
	var reads atomic.Int32
	st := testStatus()
	id := newIdentity(func(context.Context) (tailnet.Status, error) {
		reads.Add(1)
		return st, nil
	})
	id.local = func(netip.Addr, tailnet.Device) bool { return false }
	ctx := context.Background()
	if v := id.onTailnet(ctx, netip.MustParseAddr("100.64.0.2")); v.Refused != "" || reads.Load() != 1 {
		t.Fatalf("first: %+v, %d reads", v, reads.Load())
	}
	newcomer := netip.MustParseAddr("100.64.0.5")
	if v := id.onTailnet(ctx, newcomer); v.Refused != RefusedUnknown || reads.Load() != 2 {
		t.Fatalf("unknown: %+v, %d reads", v, reads.Load())
	}
	st.Peers = append(st.Peers, tailnet.Device{ID: "new", UserID: 1, Addrs: []netip.Addr{newcomer}})
	if v := id.onTailnet(ctx, newcomer); v.Refused != RefusedUnknown || reads.Load() != 2 {
		t.Fatalf("again within missEvery: %+v, %d reads", v, reads.Load())
	}
	id.mu.Lock()
	id.misses[newcomer] = time.Now().Add(-missEvery)
	id.mu.Unlock()
	if v := id.onTailnet(ctx, newcomer); v.Refused != "" || reads.Load() != 3 {
		t.Fatalf("after missEvery: %+v, %d reads", v, reads.Load())
	}
}

func testServer(t *testing.T) *Server {
	t.Helper()
	return testServerWith(t, Options{})
}

func testServerWith(t *testing.T, opt Options) *Server {
	t.Helper()
	opt.Tailnet = func(context.Context) (tailnet.Status, error) { return testStatus(), nil }
	s := New(opt)
	s.who.local = func(netip.Addr, tailnet.Device) bool { return false }
	name := host
	s.host.Store(&name)
	return s
}

func request(s *Server, method, target, from string, header map[string]string) *httptest.ResponseRecorder {
	return send(s, method, target, from, "{}", header)
}

// requestBody sends a change from the console's own page.
func requestBody(s *Server, method, target, from, body string) *httptest.ResponseRecorder {
	return send(s, method, target, from, body, map[string]string{"Origin": "https://" + host + ":" + Port, "Content-Type": "application/json"})
}

func send(s *Server, method, target, from, body string, header map[string]string) *httptest.ResponseRecorder {
	return sendAt(s, self, "https://"+host+":"+Port, method, target, from, body, header)
}

// sendAt sends a request to the console at local, by base.
func sendAt(s *Server, local, base, method, target, from, body string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, base+target, strings.NewReader(body))
	r.RemoteAddr = net.JoinHostPort(from, "51234")
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, at(r, local))
	return w
}

func TestGuard(t *testing.T) {
	s := testServer(t)
	owner, friend := "100.64.0.2", "100.64.0.3"
	origin := "https://" + host + ":" + Port
	json := map[string]string{"Origin": origin, "Content-Type": "application/json"}
	for _, tc := range []struct {
		name, method, path, from string
		header                   map[string]string
		code                     int
	}{
		{"page", "GET", "/", owner, nil, 200},
		{"page for a refused device", "GET", "/", friend, nil, 200},
		{"me", "GET", "/api/me", friend, nil, 200},
		{"strings", "GET", "/api/strings", friend, nil, 200},
		{"events", "GET", "/api/events", friend, nil, 403},
		{"a header names the owner", "GET", "/api/events", friend, map[string]string{"Tailscale-User-Login": "owner@example.com"}, 403},
		{"this computer", "GET", "/api/nothing", self, nil, 404},
		{"tagged", "GET", "/api/events", "100.64.0.4", nil, 403},
		{"change", "POST", "/api/nothing", owner, json, 404},
		{"change from a refused device", "POST", "/api/nothing", friend, json, 403},
		{"change without origin", "POST", "/api/nothing", owner, map[string]string{"Content-Type": "application/json"}, 403},
		{"change from another site", "POST", "/api/nothing", owner, map[string]string{"Origin": "https://evil.example", "Content-Type": "application/json"}, 403},
		{"change from a form", "POST", "/api/nothing", owner, map[string]string{"Origin": origin, "Content-Type": "text/plain"}, 415},
	} {
		if w := request(s, tc.method, tc.path, tc.from, tc.header); w.Code != tc.code {
			t.Errorf("%s: %d %s, want %d", tc.name, w.Code, w.Body, tc.code)
		}
	}

	w := request(s, "GET", "/api/me", friend, nil)
	if !strings.Contains(w.Body.String(), `"refused":"other_user"`) {
		t.Errorf("me for another person: %s", w.Body)
	}
	if w := request(s, "GET", "/api/me", owner, nil); !strings.Contains(w.Body.String(), `"device":"phone"`) || strings.Contains(w.Body.String(), "refused") {
		t.Errorf("me for the owner: %s", w.Body)
	}
	if w := request(s, "GET", "/", owner, nil); !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("page headers: %v", w.Header())
	}
	if w := request(s, "GET", "/app.js", owner, nil); !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
		t.Errorf("app.js: %v", w.Header())
	}

	// Another name for this computer's address (DNS rebinding).
	if w := sendAt(s, self, "https://evil.example:"+Port, "GET", "/api/me", owner, "", nil); w.Code != http.StatusMisdirectedRequest {
		t.Errorf("another host: %d", w.Code)
	}
}

// On this computer the console answers anyone, at localhost, over HTTP.
func TestGuardLocal(t *testing.T) {
	s := testServer(t)
	base := "http://localhost:" + Port
	for _, tc := range []struct {
		name, local, base, method, from string
		header                          map[string]string
		code                            int
	}{
		{"read", "127.0.0.1", base, "GET", "127.0.0.1", nil, 404},
		{"read over IPv6", "::1", "http://[::1]:" + Port, "GET", "::1", nil, 404},
		{"change", "127.0.0.1", base, "POST", "127.0.0.1", map[string]string{"Origin": base, "Content-Type": "application/json"}, 404},
		{"change from another origin", "127.0.0.1", base, "POST", "127.0.0.1", map[string]string{"Origin": "https://localhost:" + Port, "Content-Type": "application/json"}, 403},
		{"another name", "127.0.0.1", "http://evil.example:" + Port, "GET", "127.0.0.1", nil, 421},
		{"the tailnet name", "127.0.0.1", "http://" + host + ":" + Port, "GET", "127.0.0.1", nil, 421},
	} {
		if w := sendAt(s, tc.local, tc.base, tc.method, "/api/nothing", tc.from, "{}", tc.header); w.Code != tc.code {
			t.Errorf("%s: %d %s, want %d", tc.name, w.Code, w.Body, tc.code)
		}
	}
}

// On the local network the console answers any local address, while it
// may, at its own address.
func TestGuardLAN(t *testing.T) {
	s := testServer(t)
	const local = "192.168.1.10"
	base := "https://" + local + ":" + Port
	get := func(base, from string) int {
		return sendAt(s, local, base, "GET", "/api/nothing", from, "", nil).Code
	}
	if code := get(base, "192.168.1.20"); code != 403 {
		t.Fatalf("not allowed on the local network: %d", code)
	}
	s.lan.Store(true)
	for _, tc := range []struct {
		name, base, from string
		code             int
	}{
		{"a device on the network", base, "192.168.1.20", 404},
		{"a public address", base, "8.8.8.8", 403},
		{"a tailnet address", base, "100.64.0.2", 403},
		{"another name", "https://evil.example:" + Port, "192.168.1.20", 421},
		{"another address", "https://192.168.1.11:" + Port, "192.168.1.20", 421},
		{"the tailnet name", "https://" + host + ":" + Port, "192.168.1.20", 421},
	} {
		if code := get(tc.base, tc.from); code != tc.code {
			t.Errorf("%s: %d, want %d", tc.name, code, tc.code)
		}
	}
	w := sendAt(s, local, base, "POST", "/api/nothing", "192.168.1.20", "{}", map[string]string{"Origin": base, "Content-Type": "application/json"})
	if w.Code != 404 {
		t.Errorf("change: %d %s", w.Code, w.Body)
	}
}

func TestEvents(t *testing.T) {
	s := testServer(t)
	hs := httptest.NewUnstartedServer(s.handler)
	hs.Start()
	defer hs.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, "GET", hs.URL+"/api/events", nil)
	r.Host = "localhost:" + Port
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	lines := bufio.NewScanner(res.Body)
	lines.Scan() // ": hello"
	for range 3 {
		s.events.publish(evPhones)
	}
	s.events.publish(evNeeds)
	got := map[string]int{}
	deadline := time.After(5 * time.Second)
	for len(got) < 2 {
		line := make(chan string)
		go func() {
			if lines.Scan() {
				line <- lines.Text()
			}
		}()
		select {
		case l := <-line:
			if k, ok := strings.CutPrefix(l, "event: "); ok {
				got[k]++
			}
		case <-deadline:
			t.Fatalf("events: %v", got)
		}
	}
	if got[evPhones] != 1 || got[evNeeds] != 1 {
		t.Fatalf("events: %v, want phones and needs once each", got)
	}
}

func TestProblems(t *testing.T) {
	tagged := testStatus()
	tagged.Self.Tags = []string{"tag:mac"}
	noHTTPS := testStatus()
	noHTTPS.CertDomains = nil
	for _, tc := range []struct {
		name    string
		st      tailnet.Status
		err     error
		certErr error
		want    Problem
	}{
		{"not installed", tailnet.Status{State: tailnet.NotInstalled}, tailnet.ErrNotInstalled, nil, TailscaleOff},
		{"stopped", tailnet.Status{State: tailnet.Stopped}, nil, nil, TailscaleOff},
		{"tagged", tagged, nil, nil, Tagged},
		{"no https", noHTTPS, nil, nil, NoHTTPS},
		{"cert failed", testStatus(), nil, errors.New("acme: rate limited"), CertFailed},
		{"cert unreadable", testStatus(), nil, nil, CertFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(Options{
				Tailnet: func(context.Context) (tailnet.Status, error) { return tc.st, tc.err },
				Cert: func(context.Context, tailnet.Status, string) ([]byte, error) {
					return nil, tc.certErr
				},
			})
			s.Set(true, false)
			defer s.Close()
			settled := func(p Problem) bool { return p != "" && p != CertPending }
			deadline := time.Now().Add(5 * time.Second)
			for !settled(s.State().Tailnet.Problem) && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			st := s.State()
			if !st.On || st.Tailnet.Problem != tc.want || st.Tailnet.URLs != nil {
				t.Fatalf("state = %+v, want %s", st, tc.want)
			}
			if tc.certErr != nil && st.Tailnet.Detail != tc.certErr.Error() {
				t.Fatalf("detail = %q", st.Tailnet.Detail)
			}
		})
	}
}

// The owner's phone's address on another network of this computer (a
// local network that uses Tailscale's addresses) is anyone's.
func TestOtherNetwork(t *testing.T) {
	id := newIdentity(func(context.Context) (tailnet.Status, error) { return testStatus(), nil })
	phone := netip.MustParseAddr("100.64.0.2")
	id.local = func(a netip.Addr, self tailnet.Device) bool { return a == phone && self.ID == "mac" }
	if v := id.onTailnet(context.Background(), phone); v.Refused != RefusedUnknown {
		t.Fatalf("phone's address on another network: %+v", v)
	}
	if !onOtherNetwork(netip.MustParseAddr("127.0.0.1"), tailnet.Device{}) {
		t.Fatal("loopback is not on another network than Tailscale's")
	}
	self := tailnet.Device{Addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}
	if onOtherNetwork(netip.MustParseAddr("127.0.0.2"), self) {
		t.Fatal("the interface with this computer's tailnet address counts as another network")
	}
}

func selfSigned(t *testing.T, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	k, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: k})...)
}

// A new name whose certificate does not come is a failure, even with the
// old name's certificate at hand.
func TestNewNameWithoutCert(t *testing.T) {
	old := checkEvery
	checkEvery = 10 * time.Millisecond
	defer func() { checkEvery = old }()
	var renamed atomic.Bool
	s := New(Options{
		Tailnet: func(context.Context) (tailnet.Status, error) {
			st := testStatus()
			if renamed.Load() {
				st.Self.DNSName = "mini.tail1234.ts.net"
				st.CertDomains = []string{st.Self.DNSName}
			}
			return st, nil
		},
		Cert: func(_ context.Context, _ tailnet.Status, name string) ([]byte, error) {
			if name == host {
				return selfSigned(t, name), nil
			}
			return nil, errors.New("acme: rate limited")
		},
	})
	s.Set(true, false)
	defer s.Close()
	wait := func(want Problem) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for s.State().Tailnet.Problem != want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if st := s.State(); st.Tailnet.Problem != want {
			t.Fatalf("state = %+v, want %s", st, want)
		}
	}
	// The certificate came; 100.64.0.1 is not this computer's to listen on.
	wait(ListenFailed)
	renamed.Store(true)
	wait(CertFailed)
}

// Tailscale getting the certificate, which may take it a minute or more,
// keeps neither the state nor switching the console off waiting.
func TestCertPending(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	s := New(Options{
		Tailnet: func(context.Context) (tailnet.Status, error) { return testStatus(), nil },
		Cert: func(context.Context, tailnet.Status, string) ([]byte, error) {
			<-release
			return nil, errors.New("released")
		},
	})
	s.Set(true, false)
	deadline := time.Now().Add(5 * time.Second)
	for s.State().Tailnet.Problem != CertPending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if st := s.State(); st.Tailnet.Problem != CertPending {
		t.Fatalf("state = %+v, want %s", st, CertPending)
	}
	off := make(chan struct{})
	go func() {
		s.Set(false, false)
		close(off)
	}()
	select {
	case <-off:
	case <-time.After(time.Second):
		t.Fatal("switching off waits for the certificate")
	}
	if st := s.State(); st.On {
		t.Fatalf("state after off = %+v", st)
	}
}

// One address plain and another with TLS, as on this computer and the
// tailnet: HTTP/2 still works over TLS.
func TestListenersPlainAndTLS(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.Proto)) })
	pair := selfSigned(t, "localhost")
	cert, err := tls.X509KeyPair(pair, pair)
	if err != nil {
		t.Fatal(err)
	}
	l := &listeners{plain: &http.Server{Handler: ok}, secure: &http.Server{Handler: ok, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}, port: "0", log: slog.New(slog.DiscardHandler),
		names: func(_ netip.Addr, host string) bool { return host == "localhost" }}
	l.plain.ConnContext, l.secure.ConnContext = l.connContext, l.connContext
	defer l.shutdown()
	v4, v6 := netip.MustParseAddr("127.0.0.1"), netip.IPv6Loopback()
	if errs := l.listen(map[netip.Addr]bool{v4: false, v6: true}); len(errs) > 0 {
		t.Skipf("listen: %v", errs)
	}
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true}}
	for addr, want := range map[string]string{"http://" + l.on[v4].ln.Addr().String(): "HTTP/1.1", "https://" + l.on[v6].ln.Addr().String(): "HTTP/2.0"} {
		res, err := c.Get(addr)
		if err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != want {
			t.Errorf("%s: %s, want %s", addr, b, want)
		}
	}

	// Plain HTTP to the TLS address, as typed without https://.
	tlsPort := l.on[v6].ln.Addr().(*net.TCPAddr).Port
	plain := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for host, want := range map[string]int{"localhost": http.StatusPermanentRedirect, "evil.example": http.StatusMisdirectedRequest} {
		r, _ := http.NewRequest("GET", fmt.Sprintf("http://[::1]:%d/tasks?x=1", tlsPort), nil)
		r.Host = fmt.Sprintf("%s:%d", host, tlsPort)
		res, err := plain.Do(r)
		if err != nil {
			t.Fatalf("plain HTTP as %s: %v", host, err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("plain HTTP as %s: %d, want %d", host, res.StatusCode, want)
		}
		if loc := fmt.Sprintf("https://localhost:%d/tasks?x=1", tlsPort); want == http.StatusPermanentRedirect && res.Header.Get("Location") != loc {
			t.Errorf("redirect to %q, want %q", res.Header.Get("Location"), loc)
		}
	}
}

// Closing an address ends what its connections wait on, as a page's event
// stream once the local network is switched off.
func TestListenersCloseEndsConnections(t *testing.T) {
	waiting, ended := make(chan struct{}), make(chan struct{})
	wait := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		http.NewResponseController(w).Flush()
		close(waiting)
		<-r.Context().Done()
		close(ended)
	})
	l := &listeners{plain: &http.Server{Handler: wait}, secure: &http.Server{}, port: "0", log: slog.New(slog.DiscardHandler)}
	l.plain.ConnContext = l.connContext
	defer l.shutdown()
	v4 := netip.MustParseAddr("127.0.0.1")
	if errs := l.listen(map[netip.Addr]bool{v4: false}); len(errs) > 0 {
		t.Fatal(errs)
	}
	res, err := http.Get("http://" + l.on[v4].ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	<-waiting
	l.listen(map[netip.Addr]bool{})
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("the connection outlived its address")
	}
}
