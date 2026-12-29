// Package telegram is the bot's conversation: commands, buttons and texts. The
// texts are in Brazilian Portuguese.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"

	"plant-bot/internal/advisor"
	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

const handleTimeout = 30 * time.Second

// Advisor suggests the care routine of a plant.
type Advisor interface {
	Suggest(ctx context.Context, name string) (advisor.Advice, error)
}

type Config struct {
	Username string // the bot's own username, without @
	ChatID   int64
	UserIDs  []int64
	Advisor  Advisor // nil disables suggestions
	Now      func() time.Time
}

// Bot handles updates and advice one at a time, so its state needs no locking.
type Bot struct {
	api      api
	care     *care.Service
	cfg      Config
	logger   *slog.Logger
	commands []command

	drafts map[int64]*draft // by user ID
	advice chan adviceResult
}

func New(api api, service *care.Service, cfg Config, logger *slog.Logger) *Bot {
	b := &Bot{
		api:    api,
		care:   service,
		cfg:    cfg,
		logger: logger,
		drafts: make(map[int64]*draft),
		advice: make(chan adviceResult),
	}
	b.commands = b.commandList()
	return b
}

// Run handles updates until ctx is canceled, finishing the one in progress.
func (b *Bot) Run(ctx context.Context, updates <-chan telego.Update) {
	for {
		select {
		case <-ctx.Done():
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			b.handleUpdate(ctx, update)
		case result := <-b.advice:
			b.handleAdvice(ctx, result)
		}
	}
}

func (b *Bot) handleUpdate(ctx context.Context, update telego.Update) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
	defer cancel()

	var err error
	switch {
	case update.Message != nil:
		err = b.handleMessage(ctx, update.Message)
	case update.CallbackQuery != nil:
		err = b.handleCallback(ctx, update.CallbackQuery)
	}
	if err != nil {
		b.logger.Error("update failed", "update_id", update.UpdateID, "err", err)
	}
}

// inSetup reports whether the bot still lacks its group or its users. Until
// then it only answers /id.
func (b *Bot) inSetup() bool {
	return b.cfg.ChatID == 0 || len(b.cfg.UserIDs) == 0
}

func (b *Bot) allowed(chatID, userID int64) bool {
	return !b.inSetup() && chatID == b.cfg.ChatID && slices.Contains(b.cfg.UserIDs, userID)
}

func (b *Bot) handleMessage(ctx context.Context, msg *telego.Message) error {
	if msg.From == nil {
		return nil
	}
	name, args, isCommand := b.parseCommand(msg.Text)
	if b.inSetup() {
		if isCommand && name == "id" {
			return b.showIDs(ctx, msg, args)
		}
		return nil
	}
	if !b.allowed(msg.Chat.ID, msg.From.ID) {
		return nil
	}
	if !isCommand {
		return b.handleReply(ctx, msg)
	}
	i := slices.IndexFunc(b.commands, func(c command) bool { return c.name == name })
	if i < 0 {
		return b.say(ctx, "Não conheço esse comando. Veja a lista em /ajuda.")
	}
	return b.commands[i].run(ctx, msg, args)
}

// parseCommand splits "/name@bot args". It ignores commands meant for other bots.
func (b *Bot) parseCommand(text string) (name, args string, ok bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), "/")
	if !ok {
		return "", "", false
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", "", false
	}
	name, target, hasTarget := strings.Cut(fields[0], "@")
	if hasTarget && !strings.EqualFold(target, b.cfg.Username) {
		return "", "", false
	}
	return strings.ToLower(name), strings.Join(fields[1:], " "), true
}

// message is a text in Telegram's HTML with optional buttons.
type message struct {
	html    string
	buttons [][]telego.InlineKeyboardButton
	// promptFor is the message whose author must reply with text. Groups need
	// this because bots in privacy mode only receive replies to themselves.
	promptFor int
}

func (m message) keyboard() *telego.InlineKeyboardMarkup {
	if len(m.buttons) == 0 {
		return nil
	}
	return &telego.InlineKeyboardMarkup{InlineKeyboard: m.buttons}
}

func (b *Bot) send(ctx context.Context, m message) (messageID int, err error) {
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: b.cfg.ChatID},
		Text:      m.html,
		ParseMode: telego.ModeHTML,
	}
	// A nil keyboard stored in the interface field would be sent as null.
	if keyboard := m.keyboard(); keyboard != nil {
		params.ReplyMarkup = keyboard
	}
	if m.promptFor != 0 {
		params.ReplyMarkup = &telego.ForceReply{ForceReply: true, Selective: true}
		params.ReplyParameters = &telego.ReplyParameters{MessageID: m.promptFor, AllowSendingWithoutReply: true}
	}
	sent, err := b.api.SendMessage(ctx, params)
	if err != nil {
		return 0, fmt.Errorf("send message: %w", err)
	}
	return sent.MessageID, nil
}

// say sends HTML text without buttons.
func (b *Bot) say(ctx context.Context, text string) error {
	_, err := b.send(ctx, message{html: text})
	return err
}

// fail tells the user what went wrong.
func (b *Bot) fail(ctx context.Context, err error) error {
	return b.say(ctx, html.EscapeString(b.explain(err)))
}

func (b *Bot) edit(ctx context.Context, messageID int, m message) error {
	_, err := b.api.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: b.cfg.ChatID},
		MessageID:   messageID,
		Text:        m.html,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: m.keyboard(),
	})
	// Telegram refuses edits that change nothing, such as a repeated tap.
	if apiErr, ok := errors.AsType[*telegoapi.Error](err); ok &&
		strings.Contains(apiErr.Description, "message is not modified") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("edit message: %w", err)
	}
	return nil
}

func (b *Bot) answer(ctx context.Context, query *telego.CallbackQuery, text string) {
	err := b.api.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
		Text:            text,
	})
	if err != nil { // the button stops spinning by itself after a while
		b.logger.Warn("answer callback", "err", err)
	}
}

// SendReminder sends the daily message. It is safe to call while Run is active.
func (b *Bot) SendReminder(ctx context.Context, tasks []care.Task) error {
	_, err := b.send(ctx, taskMessage("Bom dia! Para conferir hoje:", tasks, b.care.Today()))
	if apiErr, ok := errors.AsType[*telegoapi.Error](err); ok &&
		apiErr.Parameters != nil && apiErr.Parameters.RetryAfter > 0 {
		return &rateLimitError{error: err, wait: time.Duration(apiErr.Parameters.RetryAfter) * time.Second}
	}
	return err
}

type rateLimitError struct {
	error
	wait time.Duration
}

func (e *rateLimitError) RetryAfter() time.Duration { return e.wait }
func (e *rateLimitError) Unwrap() error             { return e.error }

func userOf(u *telego.User) plant.User {
	return plant.User{ID: u.ID, Name: u.FirstName}
}

// explain turns an error into plain text for the user. Unexpected errors are
// logged here and described in general terms.
func (b *Bot) explain(err error) string {
	if ambiguous, ok := errors.AsType[*care.AmbiguousNameError](err); ok {
		return "Encontrei mais de uma: " + strings.Join(ambiguous.Names, ", ") + ". Repita com o nome completo."
	}
	if taken, ok := errors.AsType[*care.NameTakenError](err); ok {
		if taken.Existing.Archived {
			return taken.Existing.Name + " está arquivada. Para trazer de volta: /restaurar " + taken.Existing.Name
		}
		return "Já existe uma planta chamada " + taken.Existing.Name + "."
	}
	switch {
	case errors.Is(err, care.ErrInvalidName):
		return fmt.Sprintf("O nome precisa ter de 1 a %d caracteres.", plant.MaxNameLength)
	case errors.Is(err, care.ErrPlantNotFound):
		return "Não encontrei essa planta. Veja os nomes em /plantas."
	case errors.Is(err, care.ErrCareNotFound):
		return "Não encontrei esse registro."
	case errors.Is(err, care.ErrNewerPruning):
		return "Há uma poda ou um adiamento mais recente. Desfaça esse primeiro."
	case errors.Is(err, care.ErrFutureDate):
		return "Essa data ainda não chegou."
	case errors.Is(err, care.ErrNoPruningReminder):
		return "Essa planta não tem lembrete de poda."
	case errors.Is(err, care.ErrInvalidInterval):
		return fmt.Sprintf("Os intervalos vão de 1 a %d dias.", plant.MaxIntervalDays)
	case errors.Is(err, care.ErrTipTooLong):
		return fmt.Sprintf("A dica pode ter até %d caracteres.", plant.MaxTipLength)
	case errors.Is(err, errBadDate):
		return "Não entendi a data. Use ontem, 28/12 ou 28/12/2026."
	default:
		b.logger.Error("request failed", "err", err)
		return "Algo deu errado. Tente de novo."
	}
}
