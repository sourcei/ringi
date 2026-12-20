package notify

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/notify/store"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
)

//go:embed templates/*.json
var templateFS embed.FS

type catalog struct {
	RequestTypes map[string]string `json:"request_types"`
	Kinds        map[string]struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
	} `json:"kinds"`
}

var (
	catalogs   = map[string]catalog{}
	catalogsMu sync.Mutex
)

// loadCatalog returns the templates for a locale, falling back to English.
func loadCatalog(locale string) (catalog, error) {
	catalogsMu.Lock()
	defer catalogsMu.Unlock()
	for _, l := range []string{locale, strings.SplitN(locale, "-", 2)[0], "en"} {
		if c, ok := catalogs[l]; ok {
			return c, nil
		}
		raw, err := templateFS.ReadFile("templates/" + l + ".json")
		if err != nil {
			continue
		}
		var c catalog
		if err := json.Unmarshal(raw, &c); err != nil {
			return c, err
		}
		catalogs[l] = c
		return c, nil
	}
	return catalog{}, fmt.Errorf("notify: no templates")
}

// Message is a rendered email.
type Message struct {
	To, Subject, Body string
}

// Render renders a notification kind in a locale.
func Render(locale, kind string, data map[string]string, url string) (subject, body string, err error) {
	c, err := loadCatalog(locale)
	if err != nil {
		return "", "", err
	}
	k, ok := c.Kinds[kind]
	if !ok {
		return "", "", fmt.Errorf("notify: no template for %s", kind)
	}
	vars := map[string]string{"url": url}
	for key, v := range data {
		vars[key] = v
	}
	if label, ok := c.RequestTypes[data["request_type"]]; ok {
		vars["request_type_label"] = label
	} else {
		vars["request_type_label"] = strings.ReplaceAll(data["request_type"], "_", " ")
	}
	render := func(src string) (string, error) {
		t, err := template.New("").Option("missingkey=zero").Parse(src)
		if err != nil {
			return "", err
		}
		var b bytes.Buffer
		err = t.Execute(&b, vars)
		return b.String(), err
	}
	if subject, err = render(k.Subject); err != nil {
		return "", "", err
	}
	body, err = render(k.Body)
	return subject, body, err
}

// Mailer sends email.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// NewMailer returns an SMTP mailer, or a logging mailer when no server is set.
func NewMailer(cfg config.SMTP, log *slog.Logger) Mailer {
	if cfg.Addr == "" {
		return logMailer{log: log}
	}
	return smtpMailer{cfg: cfg}
}

type logMailer struct{ log *slog.Logger }

// Send logs that an email would be sent, without recipient or content (PII).
func (m logMailer) Send(ctx context.Context, msg Message) error {
	m.log.InfoContext(ctx, "email not sent: RINGI_SMTP_ADDR is not set", "subject_len", len(msg.Subject))
	return nil
}

type smtpMailer struct{ cfg config.SMTP }

func (m smtpMailer) Send(ctx context.Context, msg Message) error {
	host, _, err := net.SplitHostPort(m.cfg.Addr)
	if err != nil {
		return err
	}
	var auth smtp.Auth
	if m.cfg.Username != "" {
		auth = smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, host)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n",
		m.cfg.From, msg.To, mime.QEncoding.Encode("utf-8", msg.Subject))
	b.WriteString(strings.ReplaceAll(msg.Body, "\n", "\r\n"))
	from := m.cfg.From
	if i := strings.LastIndex(from, "<"); i >= 0 {
		from = strings.Trim(from[i:], "<>")
	}
	done := make(chan error, 1)
	go func() { done <- smtp.SendMail(m.cfg.Addr, auth, from, []string{msg.To}, []byte(b.String())) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SendEmailArgs emails one notification.
type SendEmailArgs struct {
	jobs.TenantArgs
	NotificationID uuid.UUID `json:"notification_id"`
}

// Kind implements river.JobArgs.
func (SendEmailArgs) Kind() string { return "notify.send_email" }

// Recipients looks up where and how to email a user.
type Recipients interface {
	Recipient(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (email, locale string, ok bool, err error)
}

// EmailWorker sends notification emails.
type EmailWorker struct {
	river.WorkerDefaults[SendEmailArgs]
	DB         *db.DB
	Mailer     Mailer
	Recipients Recipients
	PublicURL  string
}

// Timeout bounds one send.
func (w *EmailWorker) Timeout(*river.Job[SendEmailArgs]) time.Duration { return 30 * time.Second }

// Work renders and sends the email. Rendering happens inside the tenant's
// transaction; sending happens after it, so a slow server holds no locks.
func (w *EmailWorker) Work(ctx context.Context, job *river.Job[SendEmailArgs]) error {
	var msg *Message
	err := w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		n, err := store.New(tx).GetNotification(ctx, job.Args.NotificationID)
		if db.IsNoRows(err) {
			return nil // deleted with its user
		}
		if err != nil {
			return err
		}
		email, locale, ok, err := w.Recipients.Recipient(ctx, tx, n.UserID)
		if err != nil || !ok {
			return err
		}
		data := map[string]string{}
		_ = json.Unmarshal(n.Data, &data)
		link := w.PublicURL
		if n.Link != nil {
			link += *n.Link
		}
		subject, body, err := Render(locale, n.Kind, data, link)
		if err != nil {
			return err
		}
		msg = &Message{To: email, Subject: subject, Body: body}
		return nil
	})
	if err != nil || msg == nil {
		return err
	}
	return w.Mailer.Send(ctx, *msg)
}
