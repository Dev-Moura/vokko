package voice

import (
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pion/dtls/v3"
	"github.com/pion/dtls/v3/pkg/crypto/selfsign"
)

type fakeAuthorizer struct {
	sessions map[uuid.UUID]Session
}

func (f fakeAuthorizer) AuthorizeVoice(_ context.Context, sessionID uuid.UUID, token string) (Session, error) {
	s, ok := f.sessions[sessionID]
	if !ok || token != "token-"+sessionID.String() {
		return Session{}, ErrUnauthorized
	}
	return s, nil
}

func TestServerRelay(t *testing.T) {
	cert, err := selfsign.GenerateSelfSigned()
	if err != nil {
		t.Fatal(err)
	}
	port := freeUDPPort(t)
	sessionA, sessionB := uuid.New(), uuid.New()
	authorizer := fakeAuthorizer{sessions: map[uuid.UUID]Session{
		sessionA: {SessionID: sessionA, RoomName: "sala", DisplayName: "A", Role: "host"},
		sessionB: {SessionID: sessionB, RoomName: "sala", DisplayName: "B", Role: "participant"},
	}}
	srv, err := NewServerWithCertificate(slog.New(slog.NewTextHandler(io.Discard, nil)), Config{Port: port}, authorizer, cert)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve() }()
	defer func() {
		_ = srv.Close()
		select {
		case err := <-serveErr:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("serve não encerrou")
		}
	}()

	connA := dialTestDTLS(t, port, cert)
	defer connA.Close()
	connB := dialTestDTLS(t, port, cert)
	defer connB.Close()

	authPacket := func(id uuid.UUID) []byte {
		p, err := Parse(Marshal(Packet{Version: Version, Type: PacketAuth, Payload: []byte(`{"token":"token-` + id.String() + `","session_id":"` + id.String() + `"}`)}))
		if err != nil {
			t.Fatal(err)
		}
		return Marshal(p)
	}
	_ = connA.SetDeadline(time.Now().Add(3 * time.Second))
	_ = connB.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := connA.Write(authPacket(sessionA)); err != nil {
		t.Fatal(err)
	}
	if _, err := connB.Write(authPacket(sessionB)); err != nil {
		t.Fatal(err)
	}
	for _, conn := range []*dtls.Conn{connA, connB} {
		buf := make([]byte, MaxPacket)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("auth read: %v", err)
		}
		p, err := Parse(buf[:n])
		if err != nil || p.Type != PacketAuthOK {
			t.Fatalf("auth response: %+v err=%v", p, err)
		}
	}

	audio := Marshal(Packet{Version: Version, Type: PacketAudio, Sequence: 9, SenderID: sessionA, Timestamp: 42, Payload: []byte("opus-frame")})
	_ = connA.SetDeadline(time.Now().Add(3 * time.Second))
	_ = connB.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := connA.Write(audio); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, MaxPacket)
	n, err := connB.Read(buf)
	if err != nil {
		t.Fatalf("relay read: %v", err)
	}
	got, err := Parse(buf[:n])
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != PacketAudio || got.SenderID != sessionA || string(got.Payload) != "opus-frame" {
		t.Fatalf("relay packet: %+v", got)
	}
}

func TestServerRejectsInvalidAuth(t *testing.T) {
	cert, err := selfsign.GenerateSelfSigned()
	if err != nil {
		t.Fatal(err)
	}
	port := freeUDPPort(t)
	sessionID := uuid.New()
	srv, err := NewServerWithCertificate(slog.New(slog.NewTextHandler(io.Discard, nil)), Config{Port: port}, fakeAuthorizer{}, cert)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	defer srv.Close()

	conn := dialTestDTLS(t, port, cert)
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	pkt := Marshal(Packet{Version: Version, Type: PacketAuth, Payload: []byte(`{"token":"bad","session_id":"` + sessionID.String() + `"}`)})
	if _, err := conn.Write(pkt); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, MaxPacket)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(buf[:n])
	if err != nil || got.Type != PacketAuthErr {
		t.Fatalf("auth err packet: %+v err=%v", got, err)
	}
}

func dialTestDTLS(t *testing.T, port int, cert tls.Certificate) *dtls.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	conn, err := dtls.Dial("udp", addr, &dtls.Config{Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true, ExtendedMasterSecret: dtls.RequireExtendedMasterSecret})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	return conn
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	_ = pc.Close()
	return port
}
