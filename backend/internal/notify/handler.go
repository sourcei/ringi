package notify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/platform/httpx"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the notification operations of api.StrictServerInterface.
type Handler struct {
	svc *Service
}

// NewHandler returns the notifications HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

type cursor struct {
	At time.Time `json:"t"`
	ID uuid.UUID `json:"i"`
}

func (h *Handler) ListNotifications(ctx context.Context, r api.ListNotificationsRequestObject) (api.ListNotificationsResponseObject, error) {
	limit := page.DefaultLimit
	if r.Params.Limit != nil {
		limit = min(max(*r.Params.Limit, 1), page.MaxLimit)
	}
	var after *ListCursor
	if r.Params.Cursor != nil && *r.Params.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(*r.Params.Cursor)
		var c cursor
		if err != nil || json.Unmarshal(raw, &c) != nil {
			return nil, page.ErrBadCursor
		}
		after = &ListCursor{At: c.At, ID: c.ID}
	}
	unreadOnly := r.Params.UnreadOnly != nil && *r.Params.UnreadOnly
	items, more, unread, err := h.svc.List(ctx, unreadOnly, after, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListNotifications200JSONResponse{Items: make([]api.Notification, 0, len(items)), UnreadCount: int(unread)}
	for _, n := range items {
		out.Items = append(out.Items, api.Notification{Id: n.ID, Kind: n.Kind, Data: n.Data, Link: n.Link, Read: n.Read, CreatedAt: n.CreatedAt})
	}
	if more {
		last := items[len(items)-1]
		b, _ := json.Marshal(cursor{At: last.CreatedAt, ID: last.ID})
		s := base64.RawURLEncoding.EncodeToString(b)
		out.NextCursor = &s
	}
	return out, nil
}

func (h *Handler) MarkNotificationRead(ctx context.Context, r api.MarkNotificationReadRequestObject) (api.MarkNotificationReadResponseObject, error) {
	if err := h.svc.MarkRead(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.MarkNotificationRead204Response{}, nil
}

func (h *Handler) MarkAllNotificationsRead(ctx context.Context, _ api.MarkAllNotificationsReadRequestObject) (api.MarkAllNotificationsReadResponseObject, error) {
	if err := h.svc.MarkAllRead(ctx); err != nil {
		return nil, err
	}
	return api.MarkAllNotificationsRead204Response{}, nil
}

func prefsDTO(ps []Preference) api.NotificationPreferences {
	out := api.NotificationPreferences{Items: make([]api.NotificationPreference, 0, len(ps))}
	for _, p := range ps {
		out.Items = append(out.Items, api.NotificationPreference{Kind: p.Kind, Email: p.Email, Push: p.Push})
	}
	return out
}

func (h *Handler) GetNotificationPreferences(ctx context.Context, _ api.GetNotificationPreferencesRequestObject) (api.GetNotificationPreferencesResponseObject, error) {
	ps, err := h.svc.Preferences(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetNotificationPreferences200JSONResponse(prefsDTO(ps)), nil
}

func (h *Handler) SetNotificationPreferences(ctx context.Context, r api.SetNotificationPreferencesRequestObject) (api.SetNotificationPreferencesResponseObject, error) {
	in := make([]Preference, 0, len(r.Body.Items))
	for _, p := range r.Body.Items {
		in = append(in, Preference{Kind: p.Kind, Email: p.Email, Push: p.Push})
	}
	ps, err := h.svc.SetPreferences(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.SetNotificationPreferences200JSONResponse(prefsDTO(ps)), nil
}

// GetPushConfig implements api.StrictServerInterface.
func (h *Handler) GetPushConfig(_ context.Context, _ api.GetPushConfigRequestObject) (api.GetPushConfigResponseObject, error) {
	on, key := h.svc.PushConfig()
	out := api.PushConfig{Enabled: on}
	if on {
		out.PublicKey = &key
	}
	return api.GetPushConfig200JSONResponse(out), nil
}

// AddPushSubscription implements api.StrictServerInterface.
func (h *Handler) AddPushSubscription(ctx context.Context, r api.AddPushSubscriptionRequestObject) (api.AddPushSubscriptionResponseObject, error) {
	sub := Subscription{Endpoint: r.Body.Endpoint, P256dh: r.Body.Keys.P256dh, Auth: r.Body.Keys.Auth}
	sub.UserAgent = httpx.UserAgentFrom(ctx)
	if err := h.svc.Subscribe(ctx, sub); err != nil {
		return nil, err
	}
	return api.AddPushSubscription204Response{}, nil
}

// RemovePushSubscription implements api.StrictServerInterface.
func (h *Handler) RemovePushSubscription(ctx context.Context, r api.RemovePushSubscriptionRequestObject) (api.RemovePushSubscriptionResponseObject, error) {
	if err := h.svc.Unsubscribe(ctx, r.Params.Endpoint); err != nil {
		return nil, err
	}
	return api.RemovePushSubscription204Response{}, nil
}
