// Package dnsproxy reenvía consultas DNS (UDP y TCP) desde dentro del
// namespace vpnway hasta el resolver del sistema (systemd-resolved).
//
// Las apps del namespace leen /etc/resolv.conf (nameserver 127.0.0.53), pero
// ese 127.0.0.53 es el loopback del namespace, donde no hay resolver. El
// proxy escucha ahí y reenvía al 127.0.0.53 real del sistema.
package dnsproxy

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// DefaultUpstream es el stub de systemd-resolved.
const DefaultUpstream = "127.0.0.53:53"

// MaxUDPSize es el tamaño máximo de un mensaje DNS por UDP (EDNS0).
const MaxUDPSize = 65535

// Proxy reenvía mensajes DNS sin interpretarlos.
type Proxy struct {
	Upstream string
	Timeout  time.Duration
	// Dial permite sustituir la conexión al upstream (tests).
	Dial func(network, addr string) (net.Conn, error)

	mu      sync.Mutex
	queries int
}

func (p *Proxy) upstream() string {
	if p.Upstream == "" {
		return DefaultUpstream
	}
	return p.Upstream
}

func (p *Proxy) timeout() time.Duration {
	if p.Timeout == 0 {
		return 5 * time.Second
	}
	return p.Timeout
}

func (p *Proxy) dial(network string) (net.Conn, error) {
	if p.Dial != nil {
		return p.Dial(network, p.upstream())
	}
	return net.DialTimeout(network, p.upstream(), p.timeout())
}

// Queries devuelve cuántas consultas se han reenviado.
func (p *Proxy) Queries() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queries
}

func (p *Proxy) count() {
	p.mu.Lock()
	p.queries++
	p.mu.Unlock()
}

// Exchange envía una consulta UDP al upstream y devuelve la respuesta.
func (p *Proxy) Exchange(query []byte) ([]byte, error) {
	c, err := p.dial("udp")
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(p.timeout()))
	if _, err := c.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, MaxUDPSize)
	n, err := c.Read(buf)
	if err != nil {
		return nil, err
	}
	p.count()
	return buf[:n], nil
}

// ServeUDP atiende consultas UDP hasta que se cierre pc.
func (p *Proxy) ServeUDP(pc net.PacketConn) error {
	buf := make([]byte, MaxUDPSize)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		q := append([]byte(nil), buf[:n]...)
		go func() {
			if resp, err := p.Exchange(q); err == nil {
				pc.WriteTo(resp, addr)
			}
		}()
	}
}

// ServeTCP atiende conexiones TCP hasta que se cierre l.
func (p *Proxy) ServeTCP(l net.Listener) error {
	for {
		c, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go p.handleTCP(c)
	}
}

func (p *Proxy) handleTCP(c net.Conn) {
	defer c.Close()
	up, err := p.dial("tcp")
	if err != nil {
		return
	}
	defer up.Close()
	p.count()
	deadline := time.Now().Add(4 * p.timeout())
	c.SetDeadline(deadline)
	up.SetDeadline(deadline)
	done := make(chan struct{}, 2)
	go func() { io.Copy(up, c); closeWrite(up); done <- struct{}{} }()
	go func() { io.Copy(c, up); closeWrite(c); done <- struct{}{} }()
	<-done
	<-done
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	}
}
