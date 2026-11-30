package dnsproxy

import (
	"net"
	"sync"
)

// ListenAddr es donde escucha el proxy dentro del namespace.
const ListenAddr = "127.0.0.53:53"

// Server mantiene los sockets UDP y TCP del proxy y permite reiniciarlos
// (por ejemplo si el namespace se vuelve a crear).
type Server struct {
	Proxy *Proxy
	Addr  string
	// ListenPacket y Listen abren los sockets (en producción, dentro del namespace).
	ListenPacket func(network, addr string) (net.PacketConn, error)
	Listen       func(network, addr string) (net.Listener, error)

	mu sync.Mutex
	pc net.PacketConn
	l  net.Listener
	wg sync.WaitGroup
}

func (s *Server) addr() string {
	if s.Addr == "" {
		return ListenAddr
	}
	return s.Addr
}

// Start abre los sockets y empieza a servir. Llamarlo otra vez reinicia.
func (s *Server) Start() error {
	s.Stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	pc, err := s.ListenPacket("udp", s.addr())
	if err != nil {
		return err
	}
	l, err := s.Listen("tcp", s.addr())
	if err != nil {
		pc.Close()
		return err
	}
	s.pc, s.l = pc, l
	s.wg.Add(2)
	go func() { defer s.wg.Done(); s.Proxy.ServeUDP(pc) }()
	go func() { defer s.wg.Done(); s.Proxy.ServeTCP(l) }()
	return nil
}

// Running indica si el servidor tiene sockets abiertos.
func (s *Server) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pc != nil
}

// Stop cierra los sockets y espera a que terminen los bucles.
func (s *Server) Stop() {
	s.mu.Lock()
	if s.pc != nil {
		s.pc.Close()
		s.l.Close()
		s.pc, s.l = nil, nil
	}
	s.mu.Unlock()
	s.wg.Wait()
}
