// Package notify delivers notifications: in-app rows plus optional email,
// rendered from translated templates and sent by a background job.
package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/notify/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Kinds lists every notification kind users can configure, in display order.
var Kinds = []string{"approval.task_assigned", "approval.escalated", "approval.delegated", "approval.approved", "approval.rejected", "leave.cancelled"}

// ErrNotFound is returned for unknown notifications.
var ErrNotFound = problem.New(http.StatusNotFound, "not_found", "Notification not found")

// Notice is one notification to one or more users.
type Notice struct {
	UserIDs []uuid.UUID
	Kind    string
	Data    map[string]string
	Link    string
}

// Enqueuer inserts jobs transactionally.
type Enqueuer interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, args jobs.TenantJob, opts *river.InsertOpts) error
}

// Service manages notifications.
type Service struct {
	db     *db.DB
	clock  clock.Clock
	jobs   Enqueuer
	pushOn bool
	pubKey string
}

// EnablePush turns on push delivery with the server's VAPID public key.
func (s *Service) EnablePush(publicKey string) {
	s.pushOn, s.pubKey = publicKey != "", publicKey
}

// NewService returns a notification service.
func NewService(d *db.DB, c clock.Clock, j Enqueuer) *Service {
	return &Service{db: d, clock: c, jobs: j}
}

// Notify records notifications within tx and queues emails for recipients who
// want them. Delivery happens after commit, so rolled-back changes notify no one.
func (s *Service) Notify(ctx context.Context, tx pgx.Tx, n Notice) error {
	tenantID, ok := db.TenantID(ctx)
	if !ok {
		return db.ErrNoTenant
	}
	data, err := json.Marshal(n.Data)
	if err != nil {
		return err
	}
	q := store.New(tx)
	var link *string
	if n.Link != "" {
		link = &n.Link
	}
	seen := map[uuid.UUID]bool{}
	for _, uid := range n.UserIDs {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		row, err := q.CreateNotification(ctx, store.CreateNotificationParams{ID: ids.New(), TenantID: tenantID, UserID: uid, Kind: n.Kind, Data: data, Link: link, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		pref, err := q.GetPreference(ctx, store.GetPreferenceParams{UserID: uid, Kind: n.Kind})
		if db.IsNoRows(err) {
			pref, err = store.GetPreferenceRow{Email: true, Push: true}, nil // both on by default
		}
		if err != nil {
			return err
		}
		args := jobs.TenantArgs{TenantID: tenantID}
		if pref.Email {
			if err := s.jobs.EnqueueTx(ctx, tx, SendEmailArgs{TenantArgs: args, NotificationID: row.ID}, nil); err != nil {
				return err
			}
		}
		if pref.Push && s.pushOn {
			if err := s.jobs.EnqueueTx(ctx, tx, SendPushArgs{TenantArgs: args, NotificationID: row.ID}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// Notification is an in-app notification.
type Notification struct {
	ID        uuid.UUID
	Kind      string
	Data      map[string]string
	Link      *string
	Read      bool
	CreatedAt time.Time
}

func fromRow(r store.Notification) Notification {
	data := map[string]string{}
	_ = json.Unmarshal(r.Data, &data)
	return Notification{ID: r.ID, Kind: r.Kind, Data: data, Link: r.Link, Read: r.ReadAt != nil, CreatedAt: r.CreatedAt}
}

func (s *Service) mine(ctx context.Context, fn func(ctx context.Context, q *store.Queries, p authz.Principal) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, store.New(tx), p) })
}

// ListCursor is a position in the newest-first list.
type ListCursor struct {
	At time.Time
	ID uuid.UUID
}

// List returns the caller's notifications, newest first.
func (s *Service) List(ctx context.Context, unreadOnly bool, after *ListCursor, limit int) (out []Notification, more bool, unread int64, err error) {
	err = s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		params := store.ListNotificationsParams{UserID: p.UserID, UnreadOnly: unreadOnly, RowLimit: int32(limit + 1)}
		if after != nil {
			params.AfterAt, params.AfterID = &after.At, &after.ID
		}
		rows, err := q.ListNotifications(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows, more = rows[:limit], true
		}
		for _, r := range rows {
			out = append(out, fromRow(r))
		}
		unread, err = q.CountUnread(ctx, p.UserID)
		return err
	})
	return out, more, unread, err
}

// MarkRead marks one of the caller's notifications read.
func (s *Service) MarkRead(ctx context.Context, id uuid.UUID) error {
	return s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		n, err := q.GetNotification(ctx, id)
		if db.IsNoRows(err) || (err == nil && n.UserID != p.UserID) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = q.MarkRead(ctx, store.MarkReadParams{ID: id, UserID: p.UserID, Now: s.clock.Now()})
		return err
	})
}

// MarkAllRead marks all the caller's notifications read.
func (s *Service) MarkAllRead(ctx context.Context) error {
	return s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		return q.MarkAllRead(ctx, store.MarkAllReadParams{UserID: p.UserID, Now: s.clock.Now()})
	})
}

// Preference is whether a kind is also emailed.
type Preference struct {
	Kind  string
	Email bool
	// Push is nil when saving to leave it unchanged.
	Push *bool
}

// Preferences returns the caller's email preference for every kind.
func (s *Service) Preferences(ctx context.Context) (out []Preference, err error) {
	err = s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		rows, err := q.ListPreferences(ctx, p.UserID)
		if err != nil {
			return err
		}
		set := map[string]store.NotificationPreference{}
		for _, r := range rows {
			set[r.Kind] = r
		}
		for _, k := range Kinds {
			r, ok := set[k]
			push := !ok || r.Push
			out = append(out, Preference{Kind: k, Email: !ok || r.Email, Push: &push})
		}
		return nil
	})
	return out, err
}

// SetPreferences stores the caller's email preferences.
func (s *Service) SetPreferences(ctx context.Context, prefs []Preference) ([]Preference, error) {
	for _, p := range prefs {
		if !slices.Contains(Kinds, p.Kind) {
			return nil, problem.Validation(problem.FieldError{Field: "items", Code: "invalid_kind"})
		}
	}
	err := s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		for _, pref := range prefs {
			if err := q.UpsertPreference(ctx, store.UpsertPreferenceParams{TenantID: p.TenantID, UserID: p.UserID, Kind: pref.Kind, Email: pref.Email, Push: pref.Push}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Preferences(ctx)
}
