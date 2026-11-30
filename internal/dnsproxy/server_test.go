package dnsproxy

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestServerStartStopRestart(t *testing.T) {
	u, _ := fakeUpstream(t)
	s := &Server{
		Proxy:        &Proxy{Upstream: u, Timeout: time.Second},
		Addr:         "127.0.0.1:0",
		ListenPacket: net.ListenPacket,
		Listen:       net.Listen,
	}
	if s.addr() != "127.0.0.1:0" || (&Server{}).addr() != ListenAddr {
		t.Fatal("addr")
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if !s.Running() {
		t.Fatal("running")
	}
	addr := s.pc.LocalAddr().String()
	c, _ := net.Dial("udp", addr)
	c.SetDeadline(time.Now().Add(2 * time.Second))
	c.Write([]byte("x"))
	buf := make([]byte, 10)
	if n, err := c.Read(buf); err != nil || string(buf[:n]) != "R:x" {
		t.Fatal(err)
	}
	c.Close()
	if err := s.Start(); err != nil { // reinicio
		t.Fatal(err)
	}
	s.Stop()
	s.Stop() // idempotente
	if s.Running() {
		t.Fatal("stopped")
	}
}

func TestServerListenErrors(t *testing.T) {
	s := &Server{Proxy: &Proxy{},
		ListenPacket: func(string, string) (net.PacketConn, error) { return nil, errors.New("udp") },
		Listen:       net.Listen,
	}
	if err := s.Start(); err == nil || s.Running() {
		t.Fatal("udp error")
	}
	closed := false
	s = &Server{Proxy: &Proxy{},
		ListenPacket: func(n, a string) (net.PacketConn, error) {
			pc, err := net.ListenPacket("udp", "127.0.0.1:0")
			return &trackPC{PacketConn: pc, closed: &closed}, err
		},
		Listen: func(string, string) (net.Listener, error) { return nil, errors.New("tcp") },
	}
	if err := s.Start(); err == nil || !closed || s.Running() {
		t.Fatal("tcp error must close udp", closed)
	}
}

type trackPC struct {
	net.PacketConn
	closed *bool
}

func (p *trackPC) Close() error { *p.closed = true; return p.PacketConn.Close() }
