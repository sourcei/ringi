package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/notify/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// PushConfig reports whether push is available and its public key.
func (s *Service) PushConfig() (enabled bool, publicKey string) { return s.pushOn, s.pubKey }

// Subscription is a browser's push endpoint and keys.
type Subscription struct {
	Endpoint, P256dh, Auth, UserAgent string
}

// ErrPushDisabled is returned when the server has no VAPID keys.
var ErrPushDisabled = problem.New(http.StatusConflict, "push_disabled", "Push notifications are not set up on this server")

// Subscribe registers a browser for the caller. Re-registering an endpoint
// moves it to the caller (a shared device that changed hands).
func (s *Service) Subscribe(ctx context.Context, sub Subscription) error {
	if !s.pushOn {
		return ErrPushDisabled
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(sub.Endpoint) > 2048 {
		return problem.Validation(problem.FieldError{Field: "endpoint", Code: "invalid"})
	}
	if len(sub.UserAgent) > 500 {
		sub.UserAgent = sub.UserAgent[:500]
	}
	return s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		var ua *string
		if sub.UserAgent != "" {
			ua = &sub.UserAgent
		}
		_, err := q.UpsertPushSubscription(ctx, store.UpsertPushSubscriptionParams{ID: ids.New(), TenantID: p.TenantID, UserID: p.UserID,
			Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth, UserAgent: ua, Now: s.clock.Now()})
		return err
	})
}

// Unsubscribe removes one of the caller's browsers. Unknown endpoints are ignored.
func (s *Service) Unsubscribe(ctx context.Context, endpoint string) error {
	return s.mine(ctx, func(ctx context.Context, q *store.Queries, p authz.Principal) error {
		_, err := q.DeleteMyPushSubscription(ctx, store.DeleteMyPushSubscriptionParams{UserID: p.UserID, Endpoint: endpoint})
		return err
	})
}

// SendPushArgs pushes one notification to every browser of its user.
type SendPushArgs struct {
	jobs.TenantArgs
	NotificationID uuid.UUID `json:"notification_id"`
}

// Kind implements river.JobArgs.
func (SendPushArgs) Kind() string { return "notify.send_push" }

// PushSender delivers one message to one subscription. It returns
// ErrSubscriptionGone when the push service says the subscription is dead.
type PushSender interface {
	Send(ctx context.Context, sub Subscription, payload []byte) error
}

// ErrSubscriptionGone means the browser unsubscribed; the row is deleted.
var ErrSubscriptionGone = errors.New("notify: push subscription gone")

// NewPushSender returns a VAPID sender.
func NewPushSender(cfg config.Push) PushSender {
	return vapidSender{cfg: cfg, client: pushClient()}
}

type vapidSender struct {
	cfg    config.Push
	client *http.Client
}

// errBlockedAddress is returned when a push endpoint resolves to an address
// the worker must not call.
var errBlockedAddress = errors.New("notify: push endpoint resolves to a non-public address")

// pushClient calls push services only on public addresses and never follows
// redirects. Endpoints come from browsers (that is, from users), so without
// this a user could make the worker send requests into the private network.
func pushClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	dialer.Control = func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !publicAddr(ip) {
			return errBlockedAddress
		}
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dialer.DialContext
	return &http.Client{
		Transport:     transport,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// publicAddr reports whether ip is a globally routable unicast address.
func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	// Carrier-grade NAT (100.64.0.0/10) is not covered by IsPrivate.
	return !netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

func (v vapidSender) Send(ctx context.Context, sub Subscription, payload []byte) error {
	res, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&webpush.Options{Subscriber: v.cfg.Subject, VAPIDPublicKey: v.cfg.PublicKey, VAPIDPrivateKey: v.cfg.PrivateKey, TTL: 24 * 60 * 60, Urgency: webpush.UrgencyNormal, HTTPClient: v.client})
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrSubscriptionGone
	case res.StatusCode >= 300:
		return errors.New("notify: push service returned " + res.Status)
	}
	return nil
}

// PushWorker sends push notifications.
type PushWorker struct {
	river.WorkerDefaults[SendPushArgs]
	DB         *db.DB
	Sender     PushSender
	Recipients Recipients
	Clock      interface{ Now() time.Time }
	Log        *slog.Logger
}

// Timeout bounds one delivery round.
func (w *PushWorker) Timeout(*river.Job[SendPushArgs]) time.Duration { return time.Minute }

type pushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// Work renders the notification in the user's language and sends it to each
// of their browsers. Dead subscriptions are deleted; other failures retry.
func (w *PushWorker) Work(ctx context.Context, job *river.Job[SendPushArgs]) error {
	var payload []byte
	var subs []store.PushSubscription
	err := w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.GetNotification(ctx, job.Args.NotificationID)
		if db.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if subs, err = q.ListPushSubscriptions(ctx, n.UserID); err != nil || len(subs) == 0 {
			return err
		}
		_, locale, ok, err := w.Recipients.Recipient(ctx, tx, n.UserID)
		if err != nil || !ok {
			subs = nil
			return err
		}
		data := map[string]string{}
		_ = json.Unmarshal(n.Data, &data)
		link := "/notifications"
		if n.Link != nil {
			link = *n.Link
		}
		subject, body, err := Render(locale, n.Kind, data, "")
		if err != nil {
			return err
		}
		// A notification shows the email's first paragraph. It may lead into
		// the link ("...in your inbox:"), which a notification doesn't show.
		body, _, _ = strings.Cut(strings.TrimSpace(body), "\n\n")
		if b, ok := strings.CutSuffix(body, ":"); ok {
			body = b + "."
		}
		payload, err = json.Marshal(pushPayload{Title: subject, Body: body, URL: link, Tag: n.ID.String()})
		return err
	})
	if err != nil || len(subs) == 0 {
		return err
	}
	var failed error
	for _, sub := range subs {
		err := w.Sender.Send(ctx, Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, payload)
		id := sub.ID
		switch {
		case errors.Is(err, ErrSubscriptionGone):
			err = w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return store.New(tx).DeletePushSubscription(ctx, id) })
		case err == nil:
			err = w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				return store.New(tx).TouchPushSubscription(ctx, store.TouchPushSubscriptionParams{ID: id, Now: ptrTime(w.Clock.Now())})
			})
		default:
			// The endpoint host only, never keys.
			host := ""
			if u, perr := url.Parse(sub.Endpoint); perr == nil {
				host = u.Host
			}
			w.Log.WarnContext(ctx, "push delivery failed", "push_host", host, "err", err)
		}
		if err != nil {
			failed = err
		}
	}
	return failed
}

func ptrTime(t time.Time) *time.Time { return &t }
