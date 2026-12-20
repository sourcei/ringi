package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
)

const (
	issuer   = "ringi"
	audience = "ringi-api"
)

// claims are the JWT access-token claims. Roles are embedded so that requests
// can be authorised without a database round trip; they are at most one
// access-token lifetime stale.
type claims struct {
	jwt.RegisteredClaims
	TenantID uuid.UUID    `json:"tid"`
	Roles    []authz.Role `json:"roles"`
}

// Tokens issues and verifies access tokens and refresh tokens.
type Tokens struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
}

// NewTokens returns a Tokens. secret must be at least 32 bytes.
func NewTokens(secret []byte, accessTTL, refreshTTL time.Duration) *Tokens {
	return &Tokens{secret: secret, accessTTL: accessTTL, refreshTTL: refreshTTL}
}

// Issue creates a signed access token for p at time now.
func (t *Tokens) Issue(p authz.Principal, now time.Time) (string, error) {
	c := claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Audience:  jwt.ClaimStrings{audience},
			Subject:   p.UserID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(t.accessTTL)),
		},
		TenantID: p.TenantID,
		Roles:    p.Roles,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(t.secret)
}

// Verify parses and validates an access token at time now.
func (t *Tokens) Verify(token string, now time.Time) (authz.Principal, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(func() time.Time { return now }),
	)
	if err != nil {
		return authz.Principal{}, err
	}
	userID, err := uuid.Parse(c.Subject)
	if err != nil || c.TenantID == uuid.Nil {
		return authz.Principal{}, errors.New("auth: invalid token subject")
	}
	return authz.Principal{UserID: userID, TenantID: c.TenantID, Roles: c.Roles}, nil
}

// refreshToken is "<tenant uuid>.<43 chars of base64url secret>". The tenant
// prefix lets the server open the right tenant transaction before looking the
// session up; only the SHA-256 of the whole token is stored.
type refreshToken struct {
	TenantID uuid.UUID
	Raw      string
}

func newRefreshToken(tenantID uuid.UUID) (refreshToken, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return refreshToken{}, err
	}
	return refreshToken{TenantID: tenantID, Raw: tenantID.String() + "." + base64.RawURLEncoding.EncodeToString(b[:])}, nil
}

func parseRefreshToken(raw string) (refreshToken, bool) {
	prefix, secret, ok := strings.Cut(raw, ".")
	if !ok || len(secret) != 43 {
		return refreshToken{}, false
	}
	id, err := uuid.Parse(prefix)
	if err != nil || id == uuid.Nil {
		return refreshToken{}, false
	}
	return refreshToken{TenantID: id, Raw: raw}, true
}

func (r refreshToken) hash() []byte {
	sum := sha256.Sum256([]byte(r.Raw))
	return sum[:]
}
