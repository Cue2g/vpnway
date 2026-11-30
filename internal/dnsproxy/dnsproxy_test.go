package dnsproxy

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// upstream falso: responde "R:" + consulta por UDP y TCP (con prefijo de longitud).
func fakeUpstream(t *testing.T) (udpAddr, tcpAddr string) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, a, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			pc.WriteTo(append([]byte("R:"), buf[:n]...), a)
		}
	}()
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
				var n uint16
				binary.Read(c, binary.BigEndian, &n)
				q := make([]byte, n)
				io.ReadFull(c, q)
				r := append([]byte("R:"), q...)
				binary.Write(c, binary.BigEndian, uint16(len(r)))
				c.Write(r)
			}()
		}
	}()
	return pc.LocalAddr().String(), l.Addr().String()
}

func TestDefaults(t *testing.T) {
	p := &Proxy{}
	if p.upstream() != DefaultUpstream || p.timeout() != 5*time.Second {
		t.Fatal("defaults")
	}
}

func TestExchange(t *testing.T) {
	u, _ := fakeUpstream(t)
	p := &Proxy{Upstream: u, Timeout: time.Second}
	resp, err := p.Exchange([]byte("hola"))
	if err != nil || string(resp) != "R:hola" || p.Queries() != 1 {
		t.Fatal(string(resp), err)
	}
}

func TestExchangeTimeout(t *testing.T) {
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0") // nunca responde
	defer pc.Close()
	p := &Proxy{Upstream: pc.LocalAddr().String(), Timeout: 100 * time.Millisecond}
	if _, err := p.Exchange([]byte("x")); err == nil {
		t.Fatal("want timeout")
	}
}

func TestExchangeDialError(t *testing.T) {
	p := &Proxy{Dial: func(string, string) (net.Conn, error) { return nil, errors.New("no") }}
	if _, err := p.Exchange([]byte("x")); err == nil {
		t.Fatal("want error")
	}
}

type badConn struct{ net.Conn }

func (badConn) Write([]byte) (int, error)   { return 0, errors.New("write") }
func (badConn) Close() error                { return nil }
func (badConn) SetDeadline(time.Time) error { return nil }

func TestExchangeWriteError(t *testing.T) {
	p := &Proxy{Dial: func(string, string) (net.Conn, error) { return badConn{}, nil }}
	if _, err := p.Exchange([]byte("x")); err == nil {
		t.Fatal("want error")
	}
}

func TestServeUDPEndToEnd(t *testing.T) {
	u, _ := fakeUpstream(t)
	p := &Proxy{Upstream: u, Timeout: time.Second}
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	done := make(chan error)
	go func() { done <- p.ServeUDP(pc) }()

	c, _ := net.Dial("udp", pc.LocalAddr().String())
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	c.Write([]byte("q1"))
	buf := make([]byte, 100)
	n, err := c.Read(buf)
	if err != nil || string(buf[:n]) != "R:q1" {
		t.Fatal(string(buf[:n]), err)
	}
	pc.Close()
	if err := <-done; err != nil {
		t.Fatal("closing must return nil", err)
	}
}

func TestServeTCPEndToEnd(t *testing.T) {
	_, tu := fakeUpstream(t)
	p := &Proxy{Upstream: tu, Timeout: time.Second}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	done := make(chan error)
	go func() { done <- p.ServeTCP(l) }()

	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(2 * time.Second))
	binary.Write(c, binary.BigEndian, uint16(3))
	c.Write([]byte("abc"))
	var n uint16
	binary.Read(c, binary.BigEndian, &n)
	r := make([]byte, n)
	io.ReadFull(c, r)
	c.Close()
	if !bytes.Equal(r, []byte("R:abc")) {
		t.Fatalf("%q", r)
	}
	l.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p.Queries() != 1 {
		t.Fatal("count", p.Queries())
	}
}

func TestServeTCPUpstreamDown(t *testing.T) {
	p := &Proxy{Dial: func(string, string) (net.Conn, error) { return nil, errors.New("down") }}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	go p.ServeTCP(l)
	c, _ := net.Dial("tcp", l.Addr().String())
	c.SetDeadline(time.Now().Add(time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("connection should be closed")
	}
}

type errPC struct{ net.PacketConn }

func (errPC) ReadFrom([]byte) (int, net.Addr, error) { return 0, nil, errors.New("boom") }

type errListener struct{ net.Listener }

func (errListener) Accept() (net.Conn, error) { return nil, errors.New("boom") }

func TestServeErrors(t *testing.T) {
	p := &Proxy{}
	if err := p.ServeUDP(errPC{}); err == nil {
		t.Fatal("udp")
	}
	if err := p.ServeTCP(errListener{}); err == nil {
		t.Fatal("tcp")
	}
}
