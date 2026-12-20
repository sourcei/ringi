package app

import (
	"context"

	"github.com/sourcei/ringi/backend/internal/notify"
)

// LinkMailer adapts notify's templates and mailer to auth's link emails.
type LinkMailer struct{ Mailer notify.Mailer }

// SendLink renders kind in locale and sends it.
func (m LinkMailer) SendLink(ctx context.Context, to, locale, kind string, data map[string]string, url string) error {
	subject, body, err := notify.Render(locale, kind, data, url)
	if err != nil {
		return err
	}
	return m.Mailer.Send(ctx, notify.Message{To: to, Subject: subject, Body: body})
}
