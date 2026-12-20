package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func TestAccessTokenRoundTrip(t *testing.T) {
	tk := NewTokens(secret, 15*time.Minute, time.Hour)
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	p := authz.Principal{UserID: uuid.New(), TenantID: uuid.New(), Roles: []authz.Role{authz.RoleHRAdmin}}
	tok, err := tk.Issue(p, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tk.Verify(tok, now.Add(14*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != p.UserID || got.TenantID != p.TenantID || !got.Has(authz.RoleHRAdmin) {
		t.Fatalf("got %+v, want %+v", got, p)
	}
	if _, err := tk.Verify(tok, now.Add(16*time.Minute)); err == nil {
		t.Fatal("expired token accepted")
	}
}

func TestAccessTokenRejectsTampering(t *testing.T) {
	now := time.Now()
	tk := NewTokens(secret, time.Minute, time.Hour)
	p := authz.Principal{UserID: uuid.New(), TenantID: uuid.New(), Roles: []authz.Role{authz.RoleEmployee}}
	tok, _ := tk.Issue(p, now)

	other := NewTokens([]byte("ffffffffffffffffffffffffffffffff"), time.Minute, time.Hour)
	if _, err := other.Verify(tok, now); err == nil {
		t.Fatal("token signed with another secret accepted")
	}

	// alg=none must be rejected.
	c := claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: issuer, Audience: jwt.ClaimStrings{audience}, Subject: p.UserID.String(), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}, TenantID: p.TenantID}
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, c).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := tk.Verify(none, now); err == nil {
		t.Fatal("alg=none token accepted")
	}

	parts := strings.Split(tok, ".")
	if _, err := tk.Verify(parts[0]+"."+parts[1]+"x."+parts[2], now); err == nil {
		t.Fatal("modified payload accepted")
	}
}

func TestRefreshTokenFormat(t *testing.T) {
	tenantID := uuid.New()
	rt, err := newRefreshToken(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	parsed, ok := parseRefreshToken(rt.Raw)
	if !ok || parsed.TenantID != tenantID {
		t.Fatalf("parse(%q) = %+v, %v", rt.Raw, parsed, ok)
	}
	for _, bad := range []string{"", "abc", tenantID.String(), tenantID.String() + ".short", "not-a-uuid." + strings.Repeat("a", 43), uuid.Nil.String() + "." + strings.Repeat("a", 43)} {
		if _, ok := parseRefreshToken(bad); ok {
			t.Errorf("parse(%q) should fail", bad)
		}
	}
}
