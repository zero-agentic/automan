package api

import (
	"bufio"
	"io"
	"strings"
	"testing"
	"time"
)

// TestPipeHalfClose: a client can end its sending side alone, as the shim
// does when the agent ends its input, and still read the gateway's answer.
func TestPipeHalfClose(t *testing.T) {
	d := shortHome(t)
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	ln, _, err := listenSocket(d.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		b, _ := io.ReadAll(c) // ends at the client's CloseWrite
		c.Write([]byte("got " + string(b) + "\n"))
	}()
	c, err := dialSocket(d.Socket(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("hello"))
	hc, ok := c.(interface{ CloseWrite() error })
	if !ok {
		t.Fatalf("%T cannot close its sending side", c)
	}
	if err := hc.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || line != "got hello\n" {
		t.Fatalf("%q %v", line, err)
	}
}

// TestPipeIsExclusive: a second listener on the same pipe fails even
// without the lock, which Windows does not enforce.
func TestPipeIsExclusive(t *testing.T) {
	d := shortHome(t)
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	ln, _, err := listenSocket(d.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if _, _, err := listenSocket(d.Socket()); err == nil || !strings.Contains(err.Error(), "already holds the pipe") {
		t.Fatalf("second listener: %v", err)
	}
}
