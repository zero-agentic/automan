// Package webconsole is Automan's console in a web browser: the phones,
// what needs the person, tasks and the assistant, on the person's own
// devices.
//
// It listens with HTTPS on this computer's tailnet addresses, with the
// certificate Tailscale gets for its MagicDNS name, and knows who a
// request is from by the address its connection comes from
// (identity.go): only a device signed in to the tailnet as the person
// this computer is signed in as, and not tagged, gets in. There are no
// passwords, tokens or cookies, and headers such as Tailscale-User-Login
// mean nothing here.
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

// Port is where the console listens on each tailnet address.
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
	// task without one of its own runs in; set with Jobs.
	Mode func() policy.Mode
	// CanUnlock reports whether Automan may enter the phone's PIN: a PIN
	// is saved and Settings allow unlocking from this computer.
	CanUnlock func(deviceID string) bool
	// Tailnet reads Tailscale's status, Cert has it get a certificate;
	// nil runs Tailscale. Tests replace them.
	Tailnet func(ctx context.Context) (tailnet.Status, error)
	Cert    func(ctx context.Context, st tailnet.Status, name string) ([]byte, error)
}

// Problem says why the console, switched on, does not answer.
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
	// CertFailed: Tailscale could not get the certificate.
	CertFailed Problem = "cert_failed"
	// ListenFailed: the tailnet addresses could not be listened on.
	ListenFailed Problem = "listen_failed"
)

// State is the console as Settings shows it.
type State struct {
	On bool
	// URL is the console's address while it answers.
	URL string
	// Problem says why it does not answer while On; Detail in the words
	// of what failed.
	Problem Problem
	Detail  string
}

// checkEvery is how often a console that is on reads Tailscale again, to
// follow a new address, name or certificate.
var checkEvery = 30 * time.Second

// Certificate timing.
const (
	// certEvery is how often Tailscale is asked for the certificate,
	// which it renews itself as it nears its end.
	certEvery = 24 * time.Hour
	// certRetry is how soon a failed request for it is tried again.
	certRetry = 5 * time.Minute
)

// Server is the web console.
type Server struct {
	opt     Options
	log     *slog.Logger
	who     *identity
	events  *hub
	handler http.Handler

	mu     sync.Mutex
	state  State
	cancel context.CancelFunc
	done   chan struct{}
	// host is the name the console answers at, "" while it does not.
	host atomic.Pointer[string]

	// sockets counts the video connections open.
	sockets atomic.Int32
	// pressing is the one session holding a finger down, by phone.
	pressMu  sync.Mutex
	pressing map[string]*session

	aways awayCache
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
	s := &Server{opt: opt, log: opt.Log, events: newHub(), pressing: map[string]*session{}}
	s.who = newIdentity(opt.Tailnet)
	s.handler = s.routes()
	return s
}

// Set switches the console on or off.
func (s *Server) Set(on bool) {
	s.mu.Lock()
	if on == s.state.On {
		s.mu.Unlock()
		return
	}
	if !on {
		cancel, done := s.cancel, s.done
		s.state, s.cancel, s.done = State{}, nil, nil
		s.mu.Unlock()
		cancel()
		<-done
		s.log.Info("web console off")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.state, s.cancel, s.done = State{On: true}, cancel, make(chan struct{})
	done := s.done
	s.mu.Unlock()
	go func() {
		defer close(done)
		s.run(ctx)
	}()
}

// State returns the console's state.
func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Close switches the console off.
func (s *Server) Close() { s.Set(false) }

func (s *Server) setState(ctx context.Context, st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() == nil {
		s.state = st
	}
}

// run keeps the console listening as Tailscale's state allows until ctx
// ends.
func (s *Server) run(ctx context.Context) {
	l := &listeners{srv: &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelDebug),
		// Pages' event streams end with the console.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}, log: s.log}
	var cert atomic.Pointer[namedCert]
	l.srv.TLSConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			if c := cert.Load(); c != nil {
				return c.cert, nil
			}
			return nil, errors.New("no certificate")
		},
	}
	go s.relayFleet(ctx)
	defer func() {
		s.host.Store(nil)
		l.shutdown()
	}()
	// tried is the last request for a certificate.
	var tried struct {
		name string
		at   time.Time
		err  error
	}
	for {
		st, problem, detail := s.check(ctx)
		if ctx.Err() != nil {
			return
		}
		s.who.store(st)
		name := st.Self.DNSName
		if problem == "" {
			c := cert.Load()
			fresh := c != nil && c.name == name && time.Since(c.at) < certEvery
			retry := tried.name != name || tried.err == nil || time.Since(tried.at) >= certRetry
			if !fresh && retry {
				got, err := s.loadCert(ctx, st)
				tried.name, tried.at, tried.err = name, time.Now(), err
				if err != nil {
					s.log.Warn("web console: certificate", "name", name, "err", err)
				} else {
					cert.Store(&namedCert{name: name, cert: got, at: time.Now()})
				}
			}
			if c := cert.Load(); c == nil || c.name != name {
				problem, detail = CertFailed, errText(tried.err)
			}
		}
		if problem == "" {
			if err := l.listen(addrs(st.Self)); err != nil {
				problem, detail = ListenFailed, err.Error()
			}
		}
		if problem != "" {
			s.host.Store(nil)
			l.closeAll()
			s.setState(ctx, State{On: true, Problem: problem, Detail: detail})
		} else {
			s.host.Store(&name)
			s.setState(ctx, State{On: true, URL: "https://" + net.JoinHostPort(name, Port)})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(checkEvery):
		}
	}
}

// namedCert is the certificate of name, got at at.
type namedCert struct {
	name string
	cert *tls.Certificate
	at   time.Time
}

// check reads Tailscale, and says what keeps the console from answering.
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

// listeners are the console's listeners, one per tailnet address, all
// serving srv.
type listeners struct {
	srv *http.Server
	log *slog.Logger
	on  map[netip.Addr]net.Listener
}

// listen makes the listeners those of want: it listens on the new
// addresses and closes those no longer wanted.
func (l *listeners) listen(want []netip.Addr) error {
	if l.on == nil {
		l.on = map[netip.Addr]net.Listener{}
	}
	for a, ln := range l.on {
		if !slices.Contains(want, a) {
			ln.Close()
			delete(l.on, a)
		}
	}
	var errs []error
	for _, a := range want {
		if l.on[a] != nil {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(a.String(), Port))
		if err != nil {
			l.log.Warn("web console: cannot listen", "addr", a, "err", err)
			errs = append(errs, err)
			continue
		}
		l.on[a] = ln
		l.log.Info("web console listening", "addr", ln.Addr())
		go func() {
			if err := l.srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				l.log.Warn("web console stopped listening", "addr", ln.Addr(), "err", err)
			}
		}()
	}
	if len(l.on) == 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (l *listeners) closeAll() {
	for a, ln := range l.on {
		ln.Close()
		delete(l.on, a)
	}
}

func (l *listeners) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if l.srv.Shutdown(ctx) != nil {
		l.srv.Close()
	}
	l.closeAll()
}
