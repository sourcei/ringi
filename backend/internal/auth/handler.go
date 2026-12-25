package auth

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

// RefreshCookieName carries the refresh token for browsers.
const RefreshCookieName = "ringi_refresh"

// CookieOptions configures the refresh-token cookie.
type CookieOptions struct {
	// Secure marks the cookie HTTPS-only. Browsers also accept Secure cookies
	// on http://localhost, so it is only off for plain-HTTP non-local hosts.
	Secure bool
	MaxAge time.Duration
}

// Handler implements the auth operations of api.StrictServerInterface.
type Handler struct {
	svc    *Service
	cookie CookieOptions
}

// NewHandler returns the auth HTTP handler.
func NewHandler(s *Service, c CookieOptions) *Handler { return &Handler{svc: s, cookie: c} }

// refreshCookie returns a Set-Cookie value holding the token (or clearing it
// when token is empty). HttpOnly keeps it from scripts; SameSite=Strict and the
// auth-only path keep it off every other request.
func (h *Handler) refreshCookie(token string) *string {
	// Secure is configurable only so plain-HTTP LAN demos work; see CookieOptions.
	c := &http.Cookie{Name: RefreshCookieName, Value: token, Path: "/api/v1/auth", HttpOnly: true, Secure: h.cookie.Secure, SameSite: http.SameSiteStrictMode} //nolint:gosec // G124: Secure is on except for plain-HTTP non-local hosts
	if token == "" {
		c.MaxAge = -1
	} else {
		c.MaxAge = int(h.cookie.MaxAge / time.Second)
	}
	v := c.String()
	return &v
}

// presented picks the refresh token from the body (API clients) or the cookie (browsers).
func presented(body *api.RefreshRequest, cookie *string) string {
	if body != nil && body.RefreshToken != nil && *body.RefreshToken != "" {
		return *body.RefreshToken
	}
	if cookie != nil {
		return *cookie
	}
	return ""
}

type hostKey struct{}

// WithHost stores the request host so Login can resolve subdomain tenants.
// The strict server does not expose the *http.Request to handlers.
func WithHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hostKey{}, r.Host)))
	})
}

// RegisterTenant handles POST /auth/register.
func (h *Handler) RegisterTenant(ctx context.Context, req api.RegisterTenantRequestObject) (api.RegisterTenantResponseObject, error) {
	b := req.Body
	t, u, err := h.svc.Register(ctx, RegisterParams{
		TenantName: b.Tenant.Name, TenantSlug: b.Tenant.Slug,
		TimeZone: deref(b.Tenant.TimeZone), Locale: deref(b.Tenant.Locale),
		AdminEmail: string(b.Admin.Email), AdminPassword: b.Admin.Password, AdminFullName: b.Admin.FullName,
		InviteToken: b.InviteToken,
	})
	if err != nil {
		return nil, err
	}
	return api.RegisterTenant201JSONResponse{Tenant: tenantDTO(t), User: userDTO(u)}, nil
}

// Login handles POST /auth/login.
func (h *Handler) Login(ctx context.Context, req api.LoginRequestObject) (api.LoginResponseObject, error) {
	host, _ := ctx.Value(hostKey{}).(string)
	pair, err := h.svc.Login(ctx, LoginParams{
		TenantSlug: deref(req.Body.Tenant), Host: host, Email: string(req.Body.Email), Password: req.Body.Password,
	})
	if err != nil {
		return nil, err
	}
	return api.Login200JSONResponse{Body: tokenDTO(pair, req.Body.CookieOnly != nil && *req.Body.CookieOnly), Headers: api.Login200ResponseHeaders{SetCookie: h.refreshCookie(pair.RefreshToken)}}, nil
}

// RefreshSession handles POST /auth/refresh.
func (h *Handler) RefreshSession(ctx context.Context, req api.RefreshSessionRequestObject) (api.RefreshSessionResponseObject, error) {
	pair, err := h.svc.Refresh(ctx, presented(req.Body, req.Params.RingiRefresh))
	if err != nil {
		return nil, err
	}
	// A caller that refreshed with the body token gets the new one in the body;
	// a cookie caller gets it only in the cookie.
	fromBody := req.Body != nil && req.Body.RefreshToken != nil && *req.Body.RefreshToken != ""
	return api.RefreshSession200JSONResponse{Body: tokenDTO(pair, !fromBody), Headers: api.RefreshSession200ResponseHeaders{SetCookie: h.refreshCookie(pair.RefreshToken)}}, nil
}

// Logout handles POST /auth/logout.
func (h *Handler) Logout(ctx context.Context, req api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	if t := presented(req.Body, req.Params.RingiRefresh); t != "" {
		if err := h.svc.Logout(ctx, t); err != nil {
			return nil, err
		}
	}
	return api.Logout204Response{Headers: api.Logout204ResponseHeaders{SetCookie: h.refreshCookie("")}}, nil
}

// GetSession handles GET /auth/session.
func (h *Handler) GetSession(ctx context.Context, _ api.GetSessionRequestObject) (api.GetSessionResponseObject, error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return nil, err
	}
	u, t, roles, err := h.svc.Session(ctx, p)
	if err != nil {
		return nil, err
	}
	out := api.GetSession200JSONResponse{User: userDTO(u), Tenant: tenantDTO(t), Roles: make([]api.Role, 0, len(roles))}
	for _, r := range roles {
		out.Roles = append(out.Roles, api.Role(r))
	}
	return out, nil
}

// tokenDTO renders a pair; cookieOnly leaves the refresh token out of the
// body because it travels only in the HttpOnly cookie.
func tokenDTO(p TokenPair, cookieOnly bool) api.TokenPair {
	out := api.TokenPair{
		AccessToken: p.AccessToken, TokenType: api.Bearer, ExpiresIn: int(p.AccessExpiresIn.Seconds()),
		RefreshExpiresIn: int(p.RefreshExpiresIn.Seconds()),
	}
	if !cookieOnly {
		out.RefreshToken = &p.RefreshToken
	}
	return out
}

func tenantDTO(t tenant.Tenant) api.Tenant {
	return api.Tenant{Id: t.ID, Name: t.Name, Slug: t.Slug, TimeZone: t.TimeZone, Locale: t.Locale, Palette: api.Palette(t.Palette), CreatedAt: t.CreatedAt}
}

func userDTO(u User) api.User {
	return api.User{Id: u.ID, Email: openapi_types.Email(u.Email), FullName: u.FullName, Status: api.UserStatus(u.Status), CreatedAt: u.CreatedAt}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// LookupOrganisationInvite handles POST /auth/organisation-invites/lookup.
func (h *Handler) LookupOrganisationInvite(ctx context.Context, req api.LookupOrganisationInviteRequestObject) (api.LookupOrganisationInviteResponseObject, error) {
	inv, err := h.svc.LookupOrganisationInvite(ctx, req.Body.Token)
	if err != nil {
		return nil, err
	}
	return api.LookupOrganisationInvite200JSONResponse{Email: openapi_types.Email(inv.Email), ExpiresAt: inv.ExpiresAt}, nil
}

// RequestPasswordReset handles POST /auth/password-reset.
func (h *Handler) RequestPasswordReset(ctx context.Context, req api.RequestPasswordResetRequestObject) (api.RequestPasswordResetResponseObject, error) {
	host, _ := ctx.Value(hostKey{}).(string)
	if err := h.svc.RequestPasswordReset(ctx, PasswordResetParams{TenantSlug: deref(req.Body.Tenant), Host: host, Email: string(req.Body.Email)}); err != nil {
		return nil, err
	}
	return api.RequestPasswordReset202Response{}, nil
}

// LookupAuthLink handles POST /auth/links/lookup.
func (h *Handler) LookupAuthLink(ctx context.Context, req api.LookupAuthLinkRequestObject) (api.LookupAuthLinkResponseObject, error) {
	info, err := h.svc.LookupLink(ctx, req.Body.Token)
	if err != nil {
		return nil, err
	}
	slug := info.OrganisationSlug
	return api.LookupAuthLink200JSONResponse{Purpose: api.AuthLinkInfoPurpose(info.Purpose), Email: openapi_types.Email(info.Email),
		FullName: info.FullName, OrganisationName: info.OrganisationName, OrganisationSlug: &slug}, nil
}

// SetPasswordWithLink handles POST /auth/links/set-password.
func (h *Handler) SetPasswordWithLink(ctx context.Context, req api.SetPasswordWithLinkRequestObject) (api.SetPasswordWithLinkResponseObject, error) {
	if err := h.svc.SetPasswordWithLink(ctx, req.Body.Token, req.Body.Password); err != nil {
		return nil, err
	}
	return api.SetPasswordWithLink204Response{}, nil
}

func inviteAdminDTO(i OrganisationInviteAdmin) api.OrganisationInviteAdmin {
	return api.OrganisationInviteAdmin{Id: i.ID, Email: openapi_types.Email(i.Email), Status: api.OrganisationInviteAdminStatus(i.Status),
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, UsedAt: i.UsedAt, RevokedAt: i.RevokedAt}
}

// ListOrganisationInvites handles GET /platform/organisation-invites.
func (h *Handler) ListOrganisationInvites(ctx context.Context, req api.ListOrganisationInvitesRequestObject) (api.ListOrganisationInvitesResponseObject, error) {
	pg, err := page.Parse(req.Params.Cursor, req.Params.Limit)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.OrganisationInvites(ctx, pg)
	if err != nil {
		return nil, err
	}
	out := api.ListOrganisationInvites200JSONResponse{Items: make([]api.OrganisationInviteAdmin, 0, len(rows)), NextCursor: next}
	for _, r := range rows {
		out.Items = append(out.Items, inviteAdminDTO(r))
	}
	return out, nil
}

// CreateOrganisationInvite handles POST /platform/organisation-invites.
func (h *Handler) CreateOrganisationInvite(ctx context.Context, req api.CreateOrganisationInviteRequestObject) (api.CreateOrganisationInviteResponseObject, error) {
	inv, raw, err := h.svc.InviteOrganisation(ctx, string(req.Body.Email))
	if err != nil {
		return nil, err
	}
	return api.CreateOrganisationInvite201JSONResponse{Invite: inviteAdminDTO(inv), Link: h.svc.RegisterLink(raw)}, nil
}

// RevokeOrganisationInvite handles POST /platform/organisation-invites/{id}/revoke.
func (h *Handler) RevokeOrganisationInvite(ctx context.Context, req api.RevokeOrganisationInviteRequestObject) (api.RevokeOrganisationInviteResponseObject, error) {
	inv, err := h.svc.RevokeOrganisationInvite(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.RevokeOrganisationInvite200JSONResponse(inviteAdminDTO(inv)), nil
}

// GetSignInOrganisation handles GET /auth/organisation.
func (h *Handler) GetSignInOrganisation(ctx context.Context, req api.GetSignInOrganisationRequestObject) (api.GetSignInOrganisationResponseObject, error) {
	host, _ := ctx.Value(hostKey{}).(string)
	o, err := h.svc.SignInOrganisationFor(ctx, deref(req.Params.Slug), host)
	if err != nil {
		return nil, err
	}
	out := api.GetSignInOrganisation200JSONResponse{Slug: o.Slug, Name: o.Name, Implied: o.Implied}
	if o.SSO != nil {
		out.Sso = &api.SignInSso{Label: o.SSO.Label, Required: o.SSO.Required}
	}
	return out, nil
}
