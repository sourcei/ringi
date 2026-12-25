package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/sourcei/ringi/backend/internal/api"
)

// SSOCookieName ties a single sign-on attempt to the browser that started it.
const SSOCookieName = "ringi_sso"

// ssoCookie must be SameSite=Lax: the provider sends the browser back with a
// cross-site navigation, and a Strict cookie wouldn't come with it.
func (h *Handler) ssoCookie(value string) *string {
	c := &http.Cookie{Name: SSOCookieName, Value: value, Path: "/api/v1/auth/sso", HttpOnly: true, Secure: h.cookie.Secure, //nolint:gosec // G124: as refreshCookie
		SameSite: http.SameSiteLaxMode, MaxAge: int(ssoLoginTTL.Seconds())}
	v := c.String()
	return &v
}

// signInError is the sign-in page with the reason a single sign-on ended.
func signInError(ctx context.Context, slug string, err error) string {
	reason := SSOErrFailed
	var se *SSOError
	if errors.As(err, &se) {
		reason = se.Reason
	} else {
		slog.ErrorContext(ctx, "sso: sign-in failed", "err", err)
	}
	page := "/login"
	if slug != "" {
		page += "/" + url.PathEscape(slug)
	}
	return page + "?sso_error=" + url.QueryEscape(reason)
}

// StartSso handles GET /auth/sso/{slug}/start.
func (h *Handler) StartSso(ctx context.Context, req api.StartSsoRequestObject) (api.StartSsoResponseObject, error) {
	st, err := h.svc.StartSSO(ctx, req.Slug)
	if err != nil {
		return api.StartSso302Response{Headers: api.StartSso302ResponseHeaders{Location: signInError(ctx, st.Slug, err)}}, nil
	}
	return api.StartSso302Response{Headers: api.StartSso302ResponseHeaders{Location: st.RedirectURL, SetCookie: h.ssoCookie(st.Browser)}}, nil
}

// SsoCallback handles GET /auth/sso/{slug}/callback.
func (h *Handler) SsoCallback(ctx context.Context, req api.SsoCallbackRequestObject) (api.SsoCallbackResponseObject, error) {
	p := req.Params
	code, slug, err := h.svc.SSOCallback(ctx, SSOCallbackParams{
		Slug: req.Slug, Code: deref(p.Code), State: deref(p.State), Error: deref(p.Error), Browser: deref(p.RingiSso),
	})
	if err != nil {
		return api.SsoCallback302Response{Headers: api.SsoCallback302ResponseHeaders{Location: signInError(ctx, slug, err)}}, nil
	}
	return api.SsoCallback302Response{Headers: api.SsoCallback302ResponseHeaders{Location: "/sso/complete?code=" + url.QueryEscape(code)}}, nil
}

// ExchangeSsoCode handles POST /auth/sso/exchange. Like a cookie-only login,
// the refresh token goes only in the cookie.
func (h *Handler) ExchangeSsoCode(ctx context.Context, req api.ExchangeSsoCodeRequestObject) (api.ExchangeSsoCodeResponseObject, error) {
	pair, err := h.svc.ExchangeSSOCode(ctx, req.Body.Token, deref(req.Params.RingiSso))
	if err != nil {
		return nil, err
	}
	return api.ExchangeSsoCode200JSONResponse{Body: tokenDTO(pair, true), Headers: api.ExchangeSsoCode200ResponseHeaders{SetCookie: h.refreshCookie(pair.RefreshToken)}}, nil
}

// GetSsoSettings handles GET /organisation/sso.
func (h *Handler) GetSsoSettings(ctx context.Context, _ api.GetSsoSettingsRequestObject) (api.GetSsoSettingsResponseObject, error) {
	set, err := h.svc.GetSSOSettings(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetSsoSettings200JSONResponse(ssoDTO(set)), nil
}

// UpdateSsoSettings handles PUT /organisation/sso.
func (h *Handler) UpdateSsoSettings(ctx context.Context, req api.UpdateSsoSettingsRequestObject) (api.UpdateSsoSettingsResponseObject, error) {
	b := req.Body
	set, err := h.svc.UpdateSSOSettings(ctx, SSOSettingsInput{
		Mode: string(b.Mode), Label: b.Label, Issuer: b.Issuer, ClientID: b.ClientId, ClientSecret: b.ClientSecret, AllowedDomains: b.AllowedDomains,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateSsoSettings200JSONResponse(ssoDTO(set)), nil
}

func ssoDTO(s SSOSettings) api.SsoSettings {
	domains := s.AllowedDomains
	if domains == nil {
		domains = []string{}
	}
	return api.SsoSettings{
		Mode: api.SsoMode(s.Mode), Label: s.Label, Issuer: s.Issuer, ClientId: s.ClientID, ClientSecretSet: s.ClientSecretSet,
		AllowedDomains: domains, RedirectUri: s.RedirectURI, UpdatedAt: s.UpdatedAt,
	}
}
