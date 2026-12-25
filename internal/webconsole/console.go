// Package webconsole is Automan's console in a web browser: the phones,
// what needs the person, tasks and the assistant, on the person's own
// devices.
//
// It listens on this computer (http://localhost), with HTTPS on its
// tailnet addresses, with the certificate Tailscale gets for its MagicDNS
// name, and, while the person allows it, with HTTPS on its local network
// addresses, with a certificate of its own (lancert.go). It knows who a
// request is from by the addresses its connection comes from and goes to
// (identity.go): anyone on this computer; on the tailnet, a device signed
// in as the person this computer is signed in as, and not tagged; on the
// local network, any device. There are no passwords, tokens or cookies,
// and headers such as Tailscale-User-Login mean nothing here.
package webconsole

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/tailnet"
)

// Port is where the console listens on each of its addresses.
const Port = "7466"

// Fleet is the gateway, as the console uses it.
type Fleet interface {
	Devices() []gateway.DeviceView
	Tasks() []gateway.TaskView
	Needs() []gateway.NeedView
	Groups() []gateway.GroupView
	Subscribe(ctx context.Context) <-chan gateway.Event
	TakeOver(deviceID string) error
	HandBack(deviceID, note string) error
	Stop(deviceID string) error
	StopAll() error
	Unlock(deviceID string) error
	AddMembers(ctx context.Context, group string, devices []string) error
	RemoveMembers(ctx context.Context, group string, devices []string) error
	SetTags(ctx context.Context, deviceID string, tags []string) error
	PhoneVitals(ctx context.Context, deviceID string) (gateway.PhoneVitals, error)
	Rules() gateway.RulesView
	Away(ctx context.Context, deviceID string) (driver.Away, error)
	Stream(ctx context.Context, deviceID string, opt driver.StreamOptions) (driver.Stream, error)
	Touch(deviceID string, a driver.TouchAction, p screen.Point) error
	Key(deviceID string, k driver.Key) error
	Decide(needID string, d gateway.Decision, note string) error
	History(ctx context.Context, q gateway.HistoryQuery) ([]gateway.TaskView, error)
	Task(ctx context.Context, id string) (gateway.TaskView, bool, error)
}

// Options configure a Server.
type Options struct {
	Fleet Fleet
	Jobs  Jobs
	// Assistant is the runner's conversations, nil without one.
	Assistant Assistant
	Log       *slog.Logger
	// LiveIdle reports whether an iPhone's tile stays live while idle
	// (Settings › Phones).
	LiveIdle func(deviceID string) bool
	// Config is the model and limits Automan's tasks run with, false
	// while no model is chosen; set with Jobs.
	Config func() (operator.Config, bool)
	// Datasets are the person's datasets, nil without the app.
	Datasets *dataset.Store
	// Flows are the saved flows, Schedules the schedules, nil without the
	// app; RunSchedule runs a schedule now, as Settings' Run now does.
	Flows       *store.Store
	Schedules   *schedule.Store
	RunSchedule func(id string) error
	// Mode is the permission mode Automan's own tasks follow, which a
	// task without one of its own runs in, and whether it is the agent's
	// own rather than the default; set with Jobs.
	Mode func() (policy.Mode, bool)
	// What the assistant's box offers, set with Assistant: Models are the
	// providers of Settings › Providers, HasKey reports whether an API key
	// is saved under a name, ProviderName names a provider as Settings
	// does, and SetAsk makes model (provider/model) Ask Automan's model or
	// l its thinking level, as the box in the app does; "" leaves each as
	// it is.
	Models       func() models.List
	HasKey       func(name string) bool
	ProviderName func(p models.Provider) string
	SetAsk       func(ctx context.Context, model string, l ai.ThinkingLevel) error
	// CanUnlock reports whether Automan may unlock the phone: Settings allow
	// unlocking from this computer, and a PIN is saved that the phone has
	// not refused, or its lock asks for none.
	CanUnlock func(d gateway.DeviceView) bool
	// Dir keeps the console's certificate for the local network, so a
	// browser told to go on to it once is not asked again; "" keeps it in
	// memory only.
	Dir string
	// Tailnet reads Tailscale's status, Cert has it get a certificate;
	// nil runs Tailscale. Tests replace them.
	Tailnet func(ctx context.Context) (tailnet.Status, error)
	Cert    func(ctx context.Context, st tailnet.Status, name string) ([]byte, error)
}

// Problem says why the console does not answer on a network.
type Problem string

const (
	// TailscaleOff: Tailscale is not installed, not running or not
	// signed in here.
	TailscaleOff Problem = "tailscale_off"
	// Tagged: this computer belongs to tags, so no person owns it.
	Tagged Problem = "tagged"
	// NoHTTPS: the tailnet gives this computer no HTTPS certificate; its
	// admin turns HTTPS certificates (and MagicDNS) on.
	NoHTTPS Problem = "no_https"
	// CertPending: Tailscale is getting the certificate, which takes
	// about a minute the first time.
	CertPending Problem = "cert_pending"
	// CertFailed: the certificate could not be had.
	CertFailed Problem = "cert_failed"
	// NoNetwork: this computer has no address on a local network.
	NoNetwork Problem = "no_network"
	// ListenFailed: the addresses could not be listened on.
	ListenFailed Problem = "listen_failed"
)

// Reach is the console on one network: its addresses while it answers
// there, else why not, Detail in the words of what failed. Neither while
// it starts.
type Reach struct {
	URLs    []string
	Problem Problem
	Detail  string
}

// State is the console as Settings shows it: on this computer, on the
// tailnet, and on the local network while it is allowed there.
type State struct {
	On      bool
	Local   Reach
	Tailnet Reach
	LAN     Reach
}

// checkEvery is how often a console that is on reads Tailscale and this
// computer's addresses again, to follow a new address, name or
// certificate.
var checkEvery = 30 * time.Second

// Certificate timing.
const (
	// certEvery is how often Tailscale is asked for the certificate,
	// which it renews itself as it nears its end.
	certEvery = 24 * time.Hour
	// certRetry is how soon a failed request for it is tried again.
	certRetry = 5 * time.Minute
)

// loopback are the addresses the console answers this computer on.
var loopback = []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1}), netip.IPv6Loopback()}

// Server is the web console.
type Server struct {
	opt     Options
	log     *slog.Logger
	who     *identity
	events  *hub
	handler http.Handler
	// lanAddrs returns this computer's local network addresses.
	lanAddrs func() []netip.Addr

	mu     sync.Mutex
	state  State
	cancel context.CancelFunc
	// done is closed when the last run has closed its listeners.
	done chan struct{}
	// poke has the run look again at once.
	poke chan struct{}
	// host is the name the console answers at on the tailnet, "" while it
	// does not.
	host atomic.Pointer[string]
	// lan reports whether devices on the local network may use it.
	lan atomic.Bool

	// sockets counts the video connections open.
	sockets atomic.Int32
	// pressing is the one session holding a finger down, by phone.
	pressMu  sync.Mutex
	pressing map[string]*session

	aways awayCache
	// uploads are what pages attached to messages they did not send yet.
	uploads uploads
}

// New returns the console, off.
func New(opt Options) *Server {
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	if opt.Tailnet == nil {
		opt.Tailnet = tailnet.Read
	}
	if opt.Cert == nil {
		opt.Cert = tailnet.Cert
	}
	s := &Server{opt: opt, log: opt.Log, events: newHub(), pressing: map[string]*session{}, lanAddrs: lanAddrs, poke: make(chan struct{}, 1)}
	s.who = newIdentity(opt.Tailnet)
	s.handler = s.routes()
	return s
}

// Set switches the console on or off, and says whether devices on the
// local network may use it. It does not wait for the console to start or
// stop.
func (s *Server) Set(on, lan bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lan.Store(on && lan)
	switch {
	case on && s.cancel == nil:
		ctx, cancel := context.WithCancel(context.Background())
		prev, done := s.done, make(chan struct{})
		s.state, s.cancel, s.done = State{On: true}, cancel, done
		go func() {
			defer close(done)
			if prev != nil {
				<-prev
			}
			s.run(ctx)
		}()
	case !on && s.cancel != nil:
		s.cancel()
		s.state, s.cancel = State{}, nil
		s.log.Info("web console off")
	}
	select {
	case s.poke <- struct{}{}:
	default:
	}
}

// State returns the console's state.
func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Close switches the console off, waits for its listeners to close, and
// takes away what pages uploaded.
func (s *Server) Close() {
	defer s.uploads.clear()
	s.Set(false, false)
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *Server) setState(ctx context.Context, st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() == nil {
		s.state = st
	}
}

// run keeps the console listening where it may until ctx ends.
func (s *Server) run(ctx context.Context) {
	server := func() *http.Server {
		return &http.Server{
			Handler:           s.handler,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
			ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelDebug),
			// Pages' event streams end with the console.
			BaseContext: func(net.Listener) context.Context { return ctx },
		}
	}
	l := &listeners{plain: server(), secure: server(), port: Port, names: s.names, log: s.log}
	l.plain.ConnContext, l.secure.ConnContext = l.connContext, l.connContext
	tc := &tailCerts{fetched: make(chan struct{}, 1)}
	var lan atomic.Pointer[tls.Certificate]
	l.secure.TLSConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			var c *tls.Certificate
			if a, ok := addrOf(hello.Conn.LocalAddr()); ok && tailnet.Contains(a) {
				if n := tc.cur.Load(); n != nil {
					c = n.cert
				}
			} else {
				c = lan.Load()
			}
			if c == nil {
				return nil, errors.New("no certificate")
			}
			return c, nil
		},
	}
	go s.relayFleet(ctx)
	defer func() {
		s.host.Store(nil)
		l.shutdown()
	}()
	for {
		want := map[netip.Addr]bool{}
		for _, a := range loopback {
			want[a] = false
		}

		st, problem, detail := s.check(ctx)
		if ctx.Err() != nil {
			return
		}
		s.who.store(st)
		name := st.Self.DNSName
		if problem == "" {
			problem, detail = tc.ensure(ctx, s, st)
		}
		var tailAddrs []netip.Addr
		if problem == "" {
			tailAddrs = addrs(st.Self)
		}

		var lanReach Reach
		var lanAt []netip.Addr
		if s.lan.Load() {
			lanAt = s.lanAddrs()
			if len(lanAt) == 0 {
				lanReach.Problem = NoNetwork
			} else if c, err := lanCert(s.opt.Dir, lan.Load(), lanAt, time.Now()); err != nil {
				s.log.Warn("web console: local network certificate", "err", err)
				lanReach, lanAt = Reach{Problem: CertFailed, Detail: err.Error()}, nil
			} else {
				lan.Store(c)
			}
		}

		for _, a := range tailAddrs {
			want[a] = true
		}
		for _, a := range lanAt {
			want[a] = true
		}
		errs := l.listen(want)

		out := State{On: true, LAN: lanReach}
		out.Local = reach(loopback, errs, func(netip.Addr) string { return "http://" + net.JoinHostPort("localhost", Port) })
		if problem != "" {
			out.Tailnet = Reach{Problem: problem, Detail: detail}
		} else {
			out.Tailnet = reach(tailAddrs, errs, func(netip.Addr) string { return "https://" + net.JoinHostPort(name, Port) })
		}
		if len(lanAt) > 0 {
			out.LAN = reach(lanAt, errs, func(a netip.Addr) string { return "https://" + net.JoinHostPort(a.String(), Port) })
		}
		if len(out.Tailnet.URLs) > 0 {
			s.host.Store(&name)
		} else {
			s.host.Store(nil)
		}
		s.setState(ctx, out)

		select {
		case <-ctx.Done():
			return
		case <-s.poke:
		case <-tc.fetched:
		case <-time.After(checkEvery):
		}
	}
}

// reach is the console at addrs: url of each address listened on, without
// repeats, else why none is.
func reach(addrs []netip.Addr, errs map[netip.Addr]error, url func(netip.Addr) string) Reach {
	var r Reach
	var failed []error
	for _, a := range addrs {
		if err := errs[a]; err != nil {
			failed = append(failed, err)
		} else if u := url(a); !slices.Contains(r.URLs, u) {
			r.URLs = append(r.URLs, u)
		}
	}
	if len(r.URLs) == 0 && len(failed) > 0 {
		r.Problem, r.Detail = ListenFailed, errors.Join(failed...).Error()
	}
	return r
}

// tailCerts gets the tailnet certificate, off the run's loop: the first
// one takes Tailscale about a minute.
type tailCerts struct {
	cur atomic.Pointer[namedCert]
	// fetched has the run look again once a request ends.
	fetched chan struct{}

	mu    sync.Mutex
	busy  bool
	tried struct {
		name string
		at   time.Time
		err  error
	}
}

// namedCert is the certificate of name, got at at.
type namedCert struct {
	name string
	cert *tls.Certificate
	at   time.Time
}

// ensure has Tailscale get the certificate of st's name when there is
// none fresh and none on its way, and says why the console cannot answer
// at that name yet.
func (c *tailCerts) ensure(ctx context.Context, s *Server, st tailnet.Status) (Problem, string) {
	name := st.Self.DNSName
	have := c.cur.Load()
	fresh := have != nil && have.name == name && time.Since(have.at) < certEvery
	c.mu.Lock()
	defer c.mu.Unlock()
	if !fresh && !c.busy && (c.tried.name != name || c.tried.err == nil || time.Since(c.tried.at) >= certRetry) {
		c.busy = true
		go func() {
			got, err := s.loadCert(ctx, st)
			if err != nil {
				s.log.Warn("web console: certificate", "name", name, "err", err)
			} else {
				c.cur.Store(&namedCert{name: name, cert: got, at: time.Now()})
			}
			c.mu.Lock()
			c.busy = false
			c.tried.name, c.tried.at, c.tried.err = name, time.Now(), err
			c.mu.Unlock()
			select {
			case c.fetched <- struct{}{}:
			default:
			}
		}()
	}
	switch {
	case have != nil && have.name == name:
		return "", ""
	case c.busy:
		return CertPending, ""
	}
	return CertFailed, errText(c.tried.err)
}

// check reads Tailscale, and says what keeps the console from answering
// on the tailnet.
func (s *Server) check(ctx context.Context) (tailnet.Status, Problem, string) {
	st, err := s.opt.Tailnet(ctx)
	switch {
	case err != nil:
		return st, TailscaleOff, err.Error()
	case !st.Running():
		return st, TailscaleOff, st.Detail
	case st.Self.Tagged() || st.Self.UserID == 0:
		return st, Tagged, ""
	case st.Self.DNSName == "" || !slices.ContainsFunc(st.CertDomains, func(d string) bool { return strings.EqualFold(d, st.Self.DNSName) }):
		return st, NoHTTPS, ""
	case len(addrs(st.Self)) == 0:
		return st, TailscaleOff, ""
	}
	return st, "", ""
}

// loadCert has Tailscale get the certificate for this computer's name.
func (s *Server) loadCert(ctx context.Context, st tailnet.Status) (*tls.Certificate, error) {
	pem, err := s.opt.Cert(ctx, st, st.Self.DNSName)
	if err != nil {
		return nil, err
	}
	// The certificate and its key come as one PEM stream; each parse takes
	// its own blocks.
	c, err := tls.X509KeyPair(pem, pem)
	if err != nil {
		return nil, fmt.Errorf("read the certificate: %w", err)
	}
	return &c, nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// addrs are the addresses to listen on: the device's tailnet addresses.
func addrs(d tailnet.Device) []netip.Addr {
	var out []netip.Addr
	for _, a := range d.Addrs {
		if tailnet.Contains(a) {
			out = append(out, a)
		}
	}
	return out
}

// addrOf is a connection end's IP address.
func addrOf(a net.Addr) (netip.Addr, bool) {
	if a == nil {
		return netip.Addr{}, false
	}
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Addr{}, false
	}
	return ap.Addr().Unmap(), true
}

// relayFleet passes the gateway's events to the pages until ctx ends.
func (s *Server) relayFleet(ctx context.Context) {
	if s.opt.Fleet == nil {
		return
	}
	for ev := range s.opt.Fleet.Subscribe(ctx) {
		switch ev.Kind {
		case gateway.EventDevices:
			s.events.publish(evPhones)
		case gateway.EventTasks:
			s.events.publish(evTasks)
		case gateway.EventNeeds:
			s.events.publish(evNeeds)
		}
	}
}

// listeners are the console's listeners, one per address: secure's with
// TLS, plain's on this computer's own addresses. One server serves both
// only with HTTP/2 off when it serves plain first. Closing an address
// also ends what its connections do (connContext): the pages' event
// streams and video of a network the console no longer answers on.
type listeners struct {
	plain, secure *http.Server
	port          string
	// names reports whether host names this computer at an address,
	// for redirecting plain HTTP on a TLS listener (upgrade.go).
	names func(local netip.Addr, host string) bool
	log   *slog.Logger

	mu sync.Mutex
	on map[netip.Addr]listener
}

type listener struct {
	ln  net.Listener
	tls bool
	// ctx ends when the address is closed.
	ctx    context.Context
	cancel context.CancelFunc
}

// connContext is the context of a connection to the console: it ends with
// the connection's address.
func (l *listeners) connContext(ctx context.Context, c net.Conn) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	a, ok := addrOf(c.LocalAddr())
	l.mu.Lock()
	x, open := l.on[a]
	l.mu.Unlock()
	if !ok || !open {
		cancel()
		return ctx
	}
	context.AfterFunc(x.ctx, cancel)
	return ctx
}

// listen makes the listeners those of want, each address with TLS or
// not: it listens on the new addresses and closes those no longer
// wanted. It returns the errors of the addresses it could not listen on.
func (l *listeners) listen(want map[netip.Addr]bool) map[netip.Addr]error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.on == nil {
		l.on = map[netip.Addr]listener{}
	}
	for a, x := range l.on {
		if t, ok := want[a]; !ok || t != x.tls {
			x.ln.Close()
			x.cancel()
			delete(l.on, a)
		}
	}
	errs := map[netip.Addr]error{}
	for a, t := range want {
		if _, ok := l.on[a]; ok {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(a.String(), l.port))
		if err != nil {
			l.log.Warn("web console: cannot listen", "addr", a, "err", err)
			errs[a] = err
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		l.on[a] = listener{ln: ln, tls: t, ctx: ctx, cancel: cancel}
		l.log.Info("web console listening", "addr", ln.Addr(), "tls", t)
		go func() {
			var err error
			if t {
				err = l.secure.ServeTLS(upgradeListener{ln, l.names}, "", "")
			} else {
				err = l.plain.Serve(ln)
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				l.log.Warn("web console stopped listening", "addr", ln.Addr(), "err", err)
			}
		}()
	}
	return errs
}

func (l *listeners) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, srv := range []*http.Server{l.plain, l.secure} {
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for a, x := range l.on {
		x.ln.Close()
		x.cancel()
		delete(l.on, a)
	}
}
