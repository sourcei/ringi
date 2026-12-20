package auth

import (
	"net/http"
	"strings"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/httpx"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Middleware authenticates bearer tokens. Every operation requires a valid
// token unless it is in public (operations declaring `security: []` in the
// OpenAPI spec). On success the principal and tenant id are put in the context.
func Middleware(s *Service, public httpx.OperationSet) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if public.Contains(r) {
				next.ServeHTTP(w, r)
				return
			}
			scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="ringi"`)
				problem.Write(w, r, problem.ErrUnauthorized)
				return
			}
			p, err := s.VerifyAccessToken(token)
			if err != nil {
				w.Header().Set("WWW-Authenticate", `Bearer realm="ringi", error="invalid_token"`)
				problem.Write(w, r, problem.ErrUnauthorized.WithDetail("invalid or expired access token"))
				return
			}
			ctx := authz.WithPrincipal(r.Context(), p)
			ctx = db.WithTenantID(ctx, p.TenantID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
