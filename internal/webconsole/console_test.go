package webconsole

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/tailnet"
)

const host = "mac.tail1234.ts.net"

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
		"100.64.0.1":         RefusedSelf,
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
	if v := id.of(ctx, netip.MustParseAddr("100.64.0.2")); v.Refused != "" || reads.Load() != 1 {
		t.Fatalf("first: %+v, %d reads", v, reads.Load())
	}
	newcomer := netip.MustParseAddr("100.64.0.5")
	if v := id.of(ctx, newcomer); v.Refused != RefusedUnknown || reads.Load() != 2 {
		t.Fatalf("unknown: %+v, %d reads", v, reads.Load())
	}
	st.Peers = append(st.Peers, tailnet.Device{ID: "new", UserID: 1, Addrs: []netip.Addr{newcomer}})
	if v := id.of(ctx, newcomer); v.Refused != RefusedUnknown || reads.Load() != 2 {
		t.Fatalf("again within missEvery: %+v, %d reads", v, reads.Load())
	}
	id.mu.Lock()
	id.misses[newcomer] = time.Now().Add(-missEvery)
	id.mu.Unlock()
	if v := id.of(ctx, newcomer); v.Refused != "" || reads.Load() != 3 {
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
	r := httptest.NewRequest(method, "https://"+host+":"+Port+target, strings.NewReader(body))
	r.RemoteAddr = from + ":51234"
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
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
		{"this computer", "GET", "/api/events", "100.64.0.1", nil, 403},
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
	r := httptest.NewRequest("GET", "https://evil.example:"+Port+"/api/me", nil)
	r.RemoteAddr = owner + ":51234"
	w = httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	if w.Code != http.StatusMisdirectedRequest {
		t.Errorf("another host: %d", w.Code)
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
	r.Host = host + ":" + Port
	// httptest's connections come from 127.0.0.1; let that be the phone.
	s.who = newIdentity(func(context.Context) (tailnet.Status, error) {
		st := testStatus()
		st.Peers[0].Addrs = append(st.Peers[0].Addrs, netip.MustParseAddr("127.0.0.1"))
		return st, nil
	})
	s.who.local = func(netip.Addr, tailnet.Device) bool { return false }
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
			s.Set(true)
			defer s.Close()
			deadline := time.Now().Add(5 * time.Second)
			for s.State().Problem == "" && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			st := s.State()
			if !st.On || st.Problem != tc.want || st.URL != "" {
				t.Fatalf("state = %+v, want %s", st, tc.want)
			}
			if tc.certErr != nil && st.Detail != tc.certErr.Error() {
				t.Fatalf("detail = %q", st.Detail)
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
	if v := id.of(context.Background(), phone); v.Refused != RefusedUnknown {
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
	s.Set(true)
	defer s.Close()
	wait := func(want Problem) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for s.State().Problem != want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if st := s.State(); st.Problem != want {
			t.Fatalf("state = %+v, want %s", st, want)
		}
	}
	// The certificate came; 100.64.0.1 is not this computer's to listen on.
	wait(ListenFailed)
	renamed.Store(true)
	wait(CertFailed)
}
