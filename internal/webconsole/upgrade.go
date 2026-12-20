package webconsole

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// upgradeListener answers a plain HTTP request on a TLS listener, as a
// browser sends to an address typed without https://, with a redirect to
// HTTPS at the same name, when ok says the name is this computer's at the
// address the request reached.
type upgradeListener struct {
	net.Listener
	ok func(local netip.Addr, host string) bool
}

func (l upgradeListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &upgradeConn{Conn: c, r: bufio.NewReader(c), ok: l.ok}, nil
}

type upgradeConn struct {
	net.Conn
	r     *bufio.Reader
	ok    func(local netip.Addr, host string) bool
	once  sync.Once
	plain bool
}

// tlsHandshake is the first byte of a TLS connection.
const tlsHandshake = 0x16

func (c *upgradeConn) Read(p []byte) (int, error) {
	c.once.Do(func() {
		b, err := c.r.Peek(1)
		c.plain = err == nil && b[0] != tlsHandshake
		if c.plain {
			c.redirect()
		}
	})
	if c.plain {
		return 0, io.EOF
	}
	return c.r.Read(p)
}

func (c *upgradeConn) redirect() {
	defer c.Conn.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	req, err := http.ReadRequest(c.r)
	if err != nil {
		return
	}
	ap, err := netip.ParseAddrPort(c.LocalAddr().String())
	host := hostName(req.Host)
	if err != nil || !c.ok(ap.Addr().Unmap(), host) {
		io.WriteString(c.Conn, "HTTP/1.1 421 Misdirected Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	to := "https://" + net.JoinHostPort(host, fmt.Sprint(ap.Port())) + req.URL.RequestURI()
	fmt.Fprintf(c.Conn, "HTTP/1.1 308 Permanent Redirect\r\nLocation: %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", to)
}
