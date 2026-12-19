package voice

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPacketRoundTrip(t *testing.T) {
	sender := uuid.New()
	in := Packet{Version: Version, Type: PacketAudio, Flags: 0x0007, Sequence: 123, SenderID: sender, Timestamp: 456, Payload: []byte{1, 2, 3, 4}}
	parsed, err := Parse(Marshal(in))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Version != in.Version || parsed.Type != in.Type || parsed.Flags != in.Flags || parsed.Sequence != in.Sequence || parsed.SenderID != sender || parsed.Timestamp != in.Timestamp {
		t.Fatalf("packet mismatch: %+v", parsed)
	}
	if !bytes.Equal(parsed.Payload, in.Payload) {
		t.Fatalf("payload mismatch: %v", parsed.Payload)
	}
}

func TestParseRejectsInvalidPackets(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		err  error
	}{
		{"short", make([]byte, HeaderSize-1), ErrShortPacket},
		{"bad version", func() []byte { b := Marshal(Packet{Version: Version}); b[0] = 2; return b }(), ErrBadVersion},
		{"bad length", func() []byte {
			b := Marshal(Packet{Version: Version, Payload: []byte{1}})
			binary.BigEndian.PutUint16(b[32:34], 0)
			return b
		}(), ErrBadLength},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.data)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err=%v want=%v", err, tt.err)
			}
		})
	}
}

func TestParseAuthPayload(t *testing.T) {
	sessionID := uuid.New()
	pkt := Packet{Version: Version, Type: PacketAuth, Payload: []byte(`{"token":"abc","session_id":"` + sessionID.String() + `"}`)}
	parsed, err := Parse(Marshal(pkt))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	auth, err := ParseAuthPayload(parsed.Payload)
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	if auth.Token != "abc" || auth.SessionID != sessionID.String() {
		t.Fatalf("auth mismatch: %+v", auth)
	}
}

func TestAuthMessages(t *testing.T) {
	ok, err := Parse(MarshalAuthOK())
	if err != nil || ok.Type != PacketAuthOK || len(ok.Payload) != 0 {
		t.Fatalf("auth ok: %+v err=%v", ok, err)
	}
	errPkt, err := Parse(MarshalAuthErr("UNAUTHORIZED", "no"))
	if err != nil || errPkt.Type != PacketAuthErr {
		t.Fatalf("auth err: %+v err=%v", errPkt, err)
	}
}
