package voice

import (
	"encoding/binary"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

const (
	Version = 0x01

	PacketAudio     = 0x01
	PacketKeepalive = 0x02
	PacketAuth      = 0x03
	PacketAuthOK    = 0x04
	PacketAuthErr   = 0x05

	HeaderSize = 34
	MaxPacket  = 1500
	MaxAuth    = 512
)

var (
	ErrShortPacket   = errors.New("packet too short")
	ErrBadVersion    = errors.New("bad version")
	ErrBadLength     = errors.New("bad length")
	ErrBadPacketType = errors.New("bad packet type")
)

type Packet struct {
	Version   uint8
	Type      uint8
	Flags     uint16
	Sequence  uint32
	SenderID  uuid.UUID
	Timestamp uint64
	Payload   []byte
}

func Parse(b []byte) (Packet, error) {
	if len(b) < HeaderSize {
		return Packet{}, ErrShortPacket
	}
	if len(b) > MaxPacket {
		return Packet{}, ErrBadLength
	}
	p := Packet{
		Version:   b[0],
		Type:      b[1],
		Flags:     binary.BigEndian.Uint16(b[2:4]),
		Sequence:  binary.BigEndian.Uint32(b[4:8]),
		Timestamp: binary.BigEndian.Uint64(b[24:32]),
	}
	copy(p.SenderID[:], b[8:24])
	n := int(binary.BigEndian.Uint16(b[32:34]))
	if HeaderSize+n != len(b) {
		return Packet{}, ErrBadLength
	}
	if p.Version != Version {
		return Packet{}, ErrBadVersion
	}
	p.Payload = make([]byte, n)
	copy(p.Payload, b[34:])
	return p, nil
}

func Marshal(p Packet) []byte {
	b := make([]byte, HeaderSize+len(p.Payload))
	b[0] = p.Version
	b[1] = p.Type
	binary.BigEndian.PutUint16(b[2:4], p.Flags)
	binary.BigEndian.PutUint32(b[4:8], p.Sequence)
	copy(b[8:24], p.SenderID[:])
	binary.BigEndian.PutUint64(b[24:32], p.Timestamp)
	binary.BigEndian.PutUint16(b[32:34], uint16(len(p.Payload)))
	copy(b[34:], p.Payload)
	return b
}

type AuthPayload struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
}

type AuthErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func ParseAuthPayload(payload []byte) (AuthPayload, error) {
	if len(payload) > MaxAuth {
		return AuthPayload{}, ErrBadLength
	}
	var a AuthPayload
	if err := json.Unmarshal(payload, &a); err != nil {
		return AuthPayload{}, err
	}
	if a.Token == "" || a.SessionID == "" {
		return AuthPayload{}, errors.New("missing auth fields")
	}
	return a, nil
}

func MarshalAuthOK() []byte { return Marshal(Packet{Version: Version, Type: PacketAuthOK}) }

func MarshalAuthErr(code, msg string) []byte {
	payload, _ := json.Marshal(AuthErrorPayload{Code: code, Message: msg})
	return Marshal(Packet{Version: Version, Type: PacketAuthErr, Payload: payload})
}
