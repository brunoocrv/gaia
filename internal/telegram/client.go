package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/mymmrac/telego"
)

const (
	pollTimeout = 30 * time.Second
	pollRetry   = 5 * time.Second
)

// api is the part of the Telegram client the bot sends through.
type api interface {
	SendMessage(ctx context.Context, params *telego.SendMessageParams) (*telego.Message, error)
	EditMessageText(ctx context.Context, params *telego.EditMessageTextParams) (*telego.Message, error)
	AnswerCallbackQuery(ctx context.Context, params *telego.AnswerCallbackQueryParams) error
}

// NewClient prepares a Telegram client. Its log lines may contain the token, so
// logger must redact it.
func NewClient(token string, logger *slog.Logger, opts ...telego.BotOption) (*telego.Bot, error) {
	opts = append([]telego.BotOption{
		telego.WithHTTPClient(&http.Client{Timeout: pollTimeout + 15*time.Second}),
		telego.WithLogger(clientLogger{logger}),
	}, opts...)
	client, err := telego.NewBot(token, opts...)
	if err != nil {
		return nil, fmt.Errorf("telegram client: %w", err)
	}
	return client, nil
}

type clientLogger struct{ *slog.Logger }

func (l clientLogger) Debugf(format string, args ...any) {}

func (l clientLogger) Errorf(format string, args ...any) {
	for _, arg := range args {
		if err, ok := arg.(error); ok && errors.Is(err, context.Canceled) {
			return // a normal shutdown interrupts the poll in progress
		}
	}
	l.Warn("telegram client", "msg", fmt.Sprintf(format, args...))
}

// Poll starts receiving updates. The channel closes after ctx is canceled.
func Poll(ctx context.Context, client *telego.Bot) (<-chan telego.Update, error) {
	return client.UpdatesViaLongPolling(ctx,
		&telego.GetUpdatesParams{
			Timeout:        int(pollTimeout.Seconds()),
			AllowedUpdates: []string{telego.MessageUpdates, telego.CallbackQueryUpdates},
		},
		telego.WithLongPollingRetryTimeout(pollRetry),
		// Asking for the next batch confirms the previous one. Without a buffer,
		// a shutdown cannot lose updates that were confirmed but not handled.
		telego.WithLongPollingBuffer(0))
}
