// Package service contains the business logic, depending only on domain
// contracts. Transports call into here; repositories are injected.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

const minPasswordLen = 8

// placeholderHash is a real argon2id hash of a fixed, arbitrary password,
// computed once at package load. Login compares against it on the
// "email not found" path so that an unknown-email attempt costs the same
// as a known-email/wrong-password attempt, preventing account enumeration
// via response timing. Computed via init rather than hardcoded as a const
// literal, so it can't drift out of sync with the argon2id library's hash
// encoding format.
var placeholderHash string

func init() {
	h, err := argon2id.CreateHash("placeholder-password-for-timing", argon2id.DefaultParams)
	if err != nil {
		panic("service: failed to compute placeholder argon2id hash: " + err.Error())
	}
	placeholderHash = h
}

type AuthService struct {
	users  domain.UserRepo
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewAuthService(users domain.UserRepo, secret []byte, ttl time.Duration) *AuthService {
	return &AuthService{users: users, secret: secret, ttl: ttl, now: time.Now}
}

func (s *AuthService) Register(ctx context.Context, email, password string) (domain.User, error) {
	if _, err := mail.ParseAddress(email); err != nil {
		return domain.User{}, fmt.Errorf("invalid email: %w", err)
	}
	if len(password) < minPasswordLen {
		return domain.User{}, fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	hash, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}
	u, _, err := s.users.CreateUserWithAccount(ctx, email, hash)
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *AuthService) Login(ctx context.Context, email, password string) (string, error) {
	u, err := s.users.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// Mask not-found as invalid credentials: never reveal which
			// emails have accounts. Burn the same argon2id compare cost a
			// real login would pay, so the not-found path isn't faster
			// than the wrong-password path (which would otherwise let an
			// attacker enumerate emails via timing).
			_, _ = argon2id.ComparePasswordAndHash(password, placeholderHash)
			return "", domain.ErrInvalidCredentials
		}
		return "", fmt.Errorf("get user: %w", err)
	}
	ok, err := argon2id.ComparePasswordAndHash(password, u.PasswordHash)
	if err != nil {
		return "", fmt.Errorf("compare password: %w", err)
	}
	if !ok {
		return "", domain.ErrInvalidCredentials
	}

	now := s.now()
	claims := jwt.RegisteredClaims{
		Subject:   u.ID.String(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return token, nil
}

func (s *AuthService) VerifyToken(tokenString string) (uuid.UUID, error) {
	token, err := jwt.ParseWithClaims(tokenString, &jwt.RegisteredClaims{},
		func(t *jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}),
	)
	if err != nil || !token.Valid {
		return uuid.Nil, domain.ErrInvalidCredentials
	}
	claims, ok := token.Claims.(*jwt.RegisteredClaims)
	if !ok {
		return uuid.Nil, domain.ErrInvalidCredentials
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, domain.ErrInvalidCredentials
	}
	return id, nil
}
