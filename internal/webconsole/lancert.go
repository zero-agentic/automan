package webconsole

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/zero-agentic/automan/internal/tailnet"
)

// The console's own certificate for the local network, which no
// authority signs: a browser warns about it once, and goes on to it when
// told to. It names the addresses it was made for, and is kept in
// Options.Dir so a browser told once is not asked again after a restart.
const (
	// lanCertLife stays within what Apple's devices take of a server
	// certificate.
	lanCertLife = 397 * 24 * time.Hour
	// lanCertRenew is how long before its end a new one is made.
	lanCertRenew = 30 * 24 * time.Hour
	// lanCertMaxAddrs bounds the addresses one names: those of the last
	// one are kept in the next while they fit, so a computer moving
	// between networks does not have browsers asked again on each.
	lanCertMaxAddrs = 16

	lanCertFile = "lan-cert.pem"
	lanKeyFile  = "lan-key.pem"
)

// lanCert returns the certificate for addrs at now: cur, else the one in
// dir, while it names them all and is far from its end; else a new one,
// kept in dir.
func lanCert(dir string, cur *tls.Certificate, addrs []netip.Addr, now time.Time) (*tls.Certificate, error) {
	if cur == nil && dir != "" {
		if c, err := tls.LoadX509KeyPair(filepath.Join(dir, lanCertFile), filepath.Join(dir, lanKeyFile)); err == nil {
			cur = &c
		}
	}
	if cur != nil && cur.Leaf != nil && covers(cur.Leaf, addrs, now) {
		return cur, nil
	}
	ips := slices.Clone(addrs)
	if cur != nil && cur.Leaf != nil {
		for _, ip := range cur.Leaf.IPAddresses {
			if a, ok := netip.AddrFromSlice(ip); ok && !slices.Contains(ips, a.Unmap()) {
				ips = append(ips, a.Unmap())
			}
		}
		if len(ips) > lanCertMaxAddrs {
			ips = slices.Clone(addrs)
		}
	}
	certPEM, keyPEM, err := newLANCert(ips, now)
	if err != nil {
		return nil, err
	}
	c, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	if dir != "" {
		if err := keepLANCert(dir, certPEM, keyPEM); err != nil {
			return nil, err
		}
	}
	return &c, nil
}

// covers reports whether leaf names every address and is far from its end
// at now.
func covers(leaf *x509.Certificate, addrs []netip.Addr, now time.Time) bool {
	if now.Before(leaf.NotBefore) || now.Add(lanCertRenew).After(leaf.NotAfter) {
		return false
	}
	for _, a := range addrs {
		if !slices.ContainsFunc(leaf.IPAddresses, func(ip net.IP) bool { return ip.Equal(a.AsSlice()) }) {
			return false
		}
	}
	return true
}

// newLANCert makes a certificate for ips, and its key, PEM-encoded.
func newLANCert(ips []netip.Addr, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	name, _ := os.Hostname()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{Organization: []string{"Automan"}, CommonName: name},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(lanCertLife),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, a := range ips {
		tmpl.IPAddresses = append(tmpl.IPAddresses, a.AsSlice())
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	k, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k}), nil
}

// keepLANCert writes the certificate and its key to dir, readable by this
// user only.
func keepLANCert(dir string, certPEM, keyPEM []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, b := range map[string][]byte{lanKeyFile: keyPEM, lanCertFile: certPEM} {
		tmp, err := os.CreateTemp(dir, name+".*")
		if err != nil {
			return err
		}
		_, werr := tmp.Write(b)
		cerr := tmp.Close()
		if err := errors.Join(werr, cerr); err != nil {
			os.Remove(tmp.Name())
			return err
		}
		if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
			os.Remove(tmp.Name())
			return fmt.Errorf("keep the certificate: %w", err)
		}
	}
	return nil
}

// lanAddrs are this computer's addresses on the local network: the
// private IPv4 address its traffic out leaves from (the default route's),
// else, without such a route, those of its interfaces that are up, other
// than loopback, point-to-point links (VPNs) and Tailscale's.
func lanAddrs() []netip.Addr {
	all := privateAddrs()
	// Dialing UDP sends nothing: it only picks the route.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		a, ok := addrOf(c.LocalAddr())
		c.Close()
		if ok && slices.Contains(all, a) {
			return []netip.Addr{a}
		}
	}
	return all
}

func privateAddrs() []netip.Addr {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		as, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range as {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP)
			if !ok {
				continue
			}
			if ip = ip.Unmap(); ip.Is4() && lanAddr(ip) && !slices.Contains(out, ip) {
				out = append(out, ip)
			}
		}
	}
	slices.SortFunc(out, func(a, b netip.Addr) int { return a.Compare(b) })
	return out
}

// lanAddr reports whether a is an address on a local network: private,
// and not Tailscale's.
func lanAddr(a netip.Addr) bool {
	return a.IsPrivate() && !tailnet.Contains(a)
}
