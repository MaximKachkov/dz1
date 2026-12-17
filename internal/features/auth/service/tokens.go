package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"users-api/internal/core/domain"
)

const (
	accessTokenType  = "access"
	refreshTokenType = "refresh"
)

type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type TokenSettings struct {
	AccessSecret  string
	RefreshSecret string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
}

type tokenClaims struct {
	jwt.RegisteredClaims
	Type      string `json:"type"`
	SessionID string `json:"sid,omitempty"`
}

func (s *Service) issueTokens(userID uuid.UUID) (Tokens, domain.Session, error) {
	sessionID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("generate session ID: %w", err)
	}
	return s.issueTokenPair(userID, sessionID, sessionID)
}

func (s *Service) issueTokenPair(userID, sessionID, refreshID uuid.UUID) (Tokens, domain.Session, error) {
	accessID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("generate access token ID: %w", err)
	}

	now := time.Now().UTC()
	issuedAt := jwt.NewNumericDate(now)
	accessExpiry := jwt.NewNumericDate(now.Add(s.tokens.AccessTTL))
	refreshExpiry := jwt.NewNumericDate(now.Add(s.tokens.RefreshTTL))
	access, err := signToken(s.tokens.AccessSecret, tokenClaims{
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
	refresh, err := signToken(s.tokens.RefreshSecret, refreshClaims)
	if err != nil {
		return Tokens{}, domain.Session{}, fmt.Errorf("sign refresh token: %w", err)
	}

	tokens := Tokens{AccessToken: access, RefreshToken: refresh}
	session := domain.Session{ID: sessionID, RefreshHash: sha256.Sum256([]byte(refresh)), ExpiresAt: refreshExpiry.Time}
	return tokens, session, nil
}

func signToken(secret string, claims tokenClaims) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func (s *Service) VerifyAccessToken(raw string) (uuid.UUID, error) {
	claims, err := verifyToken(raw, s.tokens.AccessSecret, accessTokenType)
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
