package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Role string

const (
	RoleHost        Role = "host"
	RolePending     Role = "pending"
	RoleParticipant Role = "participant"
)

type Claims struct {
	RoomName    string `json:"room"`
	DisplayName string `json:"name"`
	Role        Role   `json:"role"`
	jwt.RegisteredClaims
}

type TokenManager struct {
	secret []byte
	ttl    map[Role]time.Duration
}

func NewTokenManager(secret string) *TokenManager {
	return &TokenManager{
		secret: []byte(secret),
		ttl: map[Role]time.Duration{
			RoleHost:        8 * time.Hour,
			RoleParticipant: 8 * time.Hour,
			RolePending:     5 * time.Minute,
		},
	}
}

func (m *TokenManager) Issue(sessionID uuid.UUID, roomName, displayName string, role Role) (string, time.Time, error) {
	ttl, ok := m.ttl[role]
	if !ok {
		return "", time.Time{}, errors.New("role inválida")
	}
	now := time.Now().UTC()
	exp := now.Add(ttl)
	claims := Claims{
		RoomName:    roomName,
		DisplayName: displayName,
		Role:        role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sessionID.String(),
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, exp, nil
}

func (m *TokenManager) TTL(role Role) time.Duration {
	if ttl, ok := m.ttl[role]; ok {
		return ttl
	}
	return 0
}

func (m *TokenManager) Parse(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("algoritmo inválido")
		}
		return m.secret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("token inválido")
	}
	return claims, nil
}
