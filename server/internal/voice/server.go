package voice

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pion/dtls/v3"
)

var (
	ErrServerClosed = errors.New("voice server closed")
	ErrUnauthorized = errors.New("unauthorized")
	ErrRoomFull     = errors.New("room full")
)

type Session struct {
	SessionID   uuid.UUID
	RoomName    string
	DisplayName string
	Role        string
}

type SessionAuthorizer interface {
	AuthorizeVoice(ctx context.Context, sessionID uuid.UUID, token string) (Session, error)
}

type Config struct {
	Port             int
	CertFile         string
	KeyFile          string
	MaxParticipants  int
	MaxPending       int
	HandshakeTimeout time.Duration
	AuthTimeout      time.Duration
	KeepaliveTimeout time.Duration
	WriteTimeout     time.Duration
}

type Server struct {
	log         *slog.Logger
	cfg         Config
	authorizer  SessionAuthorizer
	certificate tls.Certificate

	mu       sync.Mutex
	listener net.Listener
	clients  map[uuid.UUID]*client
	pending  map[net.Addr]struct{}
	closed   bool
	wg       sync.WaitGroup
}

type client struct {
	conn      net.Conn
	session   Session
	lastSeen  time.Time
	writeMu   sync.Mutex
	closeOnce sync.Once
}

func NewServer(log *slog.Logger, cfg Config, authorizer SessionAuthorizer) (*Server, error) {
	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("carregar certificado DTLS: %w", err)
	}
	return NewServerWithCertificate(log, cfg, authorizer, cert)
}

func NewServerWithCertificate(log *slog.Logger, cfg Config, authorizer SessionAuthorizer, cert tls.Certificate) (*Server, error) {
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("porta UDP inválida: %d", cfg.Port)
	}
	if authorizer == nil {
		return nil, errors.New("authorizer obrigatório")
	}
	cfg = withDefaults(cfg)
	if log == nil {
		log = slog.Default()
	}
	return &Server{log: log, cfg: cfg, authorizer: authorizer, certificate: cert, clients: map[uuid.UUID]*client{}, pending: map[net.Addr]struct{}{}}, nil
}

func withDefaults(cfg Config) Config {
	if cfg.MaxParticipants < 1 {
		cfg.MaxParticipants = 10
	}
	if cfg.MaxPending < 1 {
		cfg.MaxPending = 20
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 10 * time.Second
	}
	if cfg.AuthTimeout <= 0 {
		cfg.AuthTimeout = 5 * time.Second
	}
	if cfg.KeepaliveTimeout <= 0 {
		cfg.KeepaliveTimeout = 90 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 5 * time.Second
	}
	return cfg
}

func (s *Server) Listen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrServerClosed
	}
	if s.listener != nil {
		return errors.New("voice server já está escutando")
	}
	laddr := &net.UDPAddr{Port: s.cfg.Port}
	listener, err := dtls.Listen("udp", laddr, &dtls.Config{
		Certificates:         []tls.Certificate{s.certificate},
		ExtendedMasterSecret: dtls.RequireExtendedMasterSecret,
		MTU:                  1200,
		OnConnectionAttempt: func(addr net.Addr) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			if len(s.pending) >= s.cfg.MaxPending {
				return errors.New("muitas tentativas de conexão pendentes")
			}
			s.pending[addr] = struct{}{}
			return nil
		},
	})
	if err != nil {
		return fmt.Errorf("escutar UDP/DTLS: %w", err)
	}
	s.listener = listener
	s.log.Info("voice DTLS escutando", "addr", listener.Addr().String(), "max_participants", s.cfg.MaxParticipants)
	return nil
}

func (s *Server) Serve() error {
	s.mu.Lock()
	listener := s.listener
	s.mu.Unlock()
	if listener == nil {
		return errors.New("voice server não está escutando")
	}
	for {
		conn, err := listener.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("aceitar conexão DTLS: %w", err)
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handleConn(conn)
		}()
	}
}

func (s *Server) ListenAndServe() error {
	if err := s.Listen(); err != nil {
		return err
	}
	return s.Serve()
}

func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	listener := s.listener
	clients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.Unlock()

	if listener != nil {
		_ = listener.Close()
	}
	for _, c := range clients {
		c.close()
	}
	s.wg.Wait()
	return nil
}

func (s *Server) handleConn(conn net.Conn) {
	defer conn.Close()
	s.mu.Lock()
	delete(s.pending, conn.RemoteAddr())
	s.mu.Unlock()
	dtlsConn, ok := conn.(*dtls.Conn)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.HandshakeTimeout)
	defer cancel()
	if err := dtlsConn.HandshakeContext(ctx); err != nil {
		s.log.Debug("handshake DTLS falhou", "remote", conn.RemoteAddr().String(), "err", err)
		return
	}

	buf := make([]byte, MaxPacket)
	_ = conn.SetReadDeadline(time.Now().Add(s.cfg.AuthTimeout))
	n, err := conn.Read(buf)
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	pkt, err := Parse(buf[:n])
	if err != nil || pkt.Type != PacketAuth {
		s.writeAuthErr(conn, "INVALID_AUTH", "Primeiro pacote deve ser AUTH.")
		return
	}
	authPayload, err := ParseAuthPayload(pkt.Payload)
	if err != nil {
		s.writeAuthErr(conn, "INVALID_AUTH", "Payload de autenticação inválido.")
		return
	}
	sessionID, err := uuid.Parse(authPayload.SessionID)
	if err != nil {
		s.writeAuthErr(conn, "UNAUTHORIZED", "Sessão inválida.")
		return
	}
	authCtx, authCancel := context.WithTimeout(context.Background(), s.cfg.AuthTimeout)
	session, err := s.authorizer.AuthorizeVoice(authCtx, sessionID, authPayload.Token)
	authCancel()
	if err != nil {
		s.writeAuthErr(conn, "UNAUTHORIZED", "Credencial de voz inválida.")
		return
	}

	c := &client{conn: conn, session: session, lastSeen: time.Now()}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if _, exists := s.clients[sessionID]; exists {
		s.mu.Unlock()
		s.writeAuthErr(conn, "ALREADY_CONNECTED", "Sessão já conectada ao canal de voz.")
		return
	}
	if len(s.clients) >= s.cfg.MaxParticipants {
		s.mu.Unlock()
		s.writeAuthErr(conn, "ROOM_FULL", "Canal de voz está cheio.")
		return
	}
	s.clients[sessionID] = c
	s.mu.Unlock()

	if err := c.write(MarshalAuthOK(), s.cfg.WriteTimeout); err != nil {
		s.remove(c)
		return
	}
	s.log.Info("voice autenticado", "session_id", sessionID.String(), "role", session.Role, "remote", conn.RemoteAddr().String())

	for {
		_ = conn.SetReadDeadline(time.Now().Add(s.cfg.KeepaliveTimeout))
		n, err := conn.Read(buf)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				s.log.Info("voice timeout por inatividade", "session_id", sessionID.String())
			}
			return
		}
		pkt, err := Parse(buf[:n])
		if err != nil {
			continue
		}
		if pkt.Type == PacketKeepalive {
			if len(pkt.Payload) != 0 {
				continue
			}
			s.touch(c)
			continue
		}
		if pkt.Type != PacketAudio {
			continue
		}
		if pkt.Flags&^uint16(0x0007) != 0 || len(pkt.Payload) == 0 {
			continue
		}
		if pkt.SenderID != sessionID {
			continue
		}
		s.touch(c)
		pkt.SenderID = sessionID
		s.broadcast(pkt, c)
	}
}

func (s *Server) touch(c *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.clients[c.session.SessionID]; ok && cur == c {
		c.lastSeen = time.Now()
	}
}

func (s *Server) broadcast(pkt Packet, from *client) {
	data := Marshal(pkt)
	s.mu.Lock()
	targets := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c != from {
			targets = append(targets, c)
		}
	}
	s.mu.Unlock()
	for _, c := range targets {
		if err := c.write(data, s.cfg.WriteTimeout); err != nil {
			s.remove(c)
		}
	}
}

func (s *Server) remove(c *client) {
	s.mu.Lock()
	cur, ok := s.clients[c.session.SessionID]
	if ok && cur == c {
		delete(s.clients, c.session.SessionID)
	}
	s.mu.Unlock()
	c.close()
	s.log.Info("voice desconectado", "session_id", c.session.SessionID.String())
}

func (s *Server) writeAuthErr(conn net.Conn, code, message string) {
	_ = conn.SetWriteDeadline(time.Now().Add(s.cfg.WriteTimeout))
	_, _ = conn.Write(MarshalAuthErr(code, message))
}

func (c *client) write(data []byte, timeout time.Duration) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	_, err := c.conn.Write(data)
	return err
}

func (c *client) close() {
	c.closeOnce.Do(func() { _ = c.conn.Close() })
}
