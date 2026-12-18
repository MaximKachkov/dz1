package token

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

const (
	accessTokenType  = "access"
	refreshTokenType = "refresh"
)

type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type Settings struct {
	AccessSecret  string
	RefreshSecret string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
}

type Manager struct {
	settings Settings
}

func NewManager(settings Settings) *Manager {
	return &Manager{settings: settings}
}

func (m *Manager) HashRefresh(raw string) [sha256.Size]byte {
	return sha256.Sum256([]byte(raw))
}
func (m *Manager) Rotate(userID, sessionID uuid.UUID) (Tokens, domain.Session, error) {
	refreshID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("generate refresh token ID: %w", err)
	}
	return m.issueTokenPair(userID, sessionID, refreshID)
}

type tokenClaims struct {
	jwt.RegisteredClaims
	Type      string `json:"type"`
	SessionID string `json:"sid,omitempty"`
}

func (m *Manager) Issue(userID uuid.UUID) (Tokens, domain.Session, error) {
	sessionID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("generate session ID: %w", err)
	}
	return m.issueTokenPair(userID, sessionID, sessionID)
}

func (m *Manager) issueTokenPair(userID, sessionID, refreshID uuid.UUID) (Tokens, domain.Session, error) {
	accessID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("generate access token ID: %w", err)
	}

	now := time.Now().UTC()
	issuedAt := jwt.NewNumericDate(now)
	accessExpiry := jwt.NewNumericDate(now.Add(m.settings.AccessTTL))
	refreshExpiry := jwt.NewNumericDate(now.Add(m.settings.RefreshTTL))
	access, err := signToken(m.settings.AccessSecret, tokenClaims{
		Type: accessTokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: userID.String(), IssuedAt: issuedAt, ExpiresAt: accessExpiry, ID: accessID.String(),
		},
	})
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("sign access token: %w", err)
	}
	refreshClaims := tokenClaims{
		Type: refreshTokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: userID.String(), IssuedAt: issuedAt, ExpiresAt: refreshExpiry, ID: refreshID.String(),
		},
	}
	// The first refresh uses the session ID as jti. Rotation assigns a new jti.
	if refreshID != sessionID {
		refreshClaims.SessionID = sessionID.String()
	}
	refresh, err := signToken(m.settings.RefreshSecret, refreshClaims)
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("sign refresh token: %w", err)
	}

	tokens := Tokens{AccessToken: access, RefreshToken: refresh}
	session := domain.Session{ID: sessionID, RefreshHash: m.HashRefresh(refresh), ExpiresAt: refreshExpiry.Time}
	return tokens, session, nil
}

func signToken(secret string, claims tokenClaims) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func (m *Manager) VerifyAccessToken(raw string) (uuid.UUID, error) {
	claims, err := verifyToken(raw, m.settings.AccessSecret, accessTokenType)
	if err != nil {
		return uuid.Nil, err
	}
	return tokenUUID(claims.Subject)
}

func verifyToken(raw, secret, purpose string) (tokenClaims, error) {
	var claims tokenClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return tokenClaims{}, fmt.Errorf("verify %s token: %w", purpose, err)
	}
	if claims.Type != purpose {
		return tokenClaims{}, fmt.Errorf("unexpected %s token type", purpose)
	}
	return claims, nil
}

func tokenUUID(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse token UUID: %w", err)
	}
	if id == uuid.Nil {
		return uuid.Nil, errors.New("token UUID is zero")
	}
	return id, nil
}

func (m *Manager) VerifyRefreshToken(raw string) (userID, sessionID uuid.UUID, err error) {
	claims, err := verifyToken(raw, m.settings.RefreshSecret, refreshTokenType)
	if err != nil {
		return uuid.Nil, uuid.Nil, domainerr.ErrInvalidRefreshToken
	}
	userID, err = tokenUUID(claims.Subject)
	if err != nil {
		return uuid.Nil, uuid.Nil, domainerr.ErrInvalidRefreshToken
	}
	sessionID, err = claims.refreshSessionID()
	if err != nil {
		return uuid.Nil, uuid.Nil, domainerr.ErrInvalidRefreshToken
	}
	return userID, sessionID, nil
}

func (claims tokenClaims) refreshSessionID() (uuid.UUID, error) {
	// Refresh tokens issued before the first rotation carry the session ID in jti.
	if claims.SessionID == "" {
		return tokenUUID(claims.ID)
	}
	return tokenUUID(claims.SessionID)
}
