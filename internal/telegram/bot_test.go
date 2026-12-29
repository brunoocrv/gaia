package telegram

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"

	"plant-bot/internal/care"
	"plant-bot/internal/plant"
	"plant-bot/internal/storage"
	"plant-bot/seed"
)

const (
	groupID = -100
	botID   = 999
)

var (
	saoPaulo = time.FixedZone("BRT", -3*60*60)
	bruno    = telego.User{ID: 1, FirstName: "Bruno"}
	ana      = telego.User{ID: 2, FirstName: "Ana"}
	stranger = telego.User{ID: 3, FirstName: "Eve"}
)

// chat is a fake Telegram group: it keeps the messages the bot sent and plays
// the users' side of the conversation.
type chat struct {
	t        *testing.T
	bot      *Bot
	care     *care.Service
	now      time.Time
	messages map[int]*sentMessage
	lastID   int
	answers  []string
	sendErr  error
}

type sentMessage struct {
	chatID     int64
	text       string
	keyboard   *telego.InlineKeyboardMarkup
	forceReply bool
	edits      int
}

func (c *chat) SendMessage(_ context.Context, p *telego.SendMessageParams) (*telego.Message, error) {
	if c.sendErr != nil {
		return nil, c.sendErr
	}
	c.lastID++
	m := &sentMessage{chatID: p.ChatID.ID, text: p.Text}
	switch markup := p.ReplyMarkup.(type) {
	case *telego.InlineKeyboardMarkup:
		m.keyboard = markup
	case *telego.ForceReply:
		m.forceReply = true
	}
	c.messages[c.lastID] = m
	return &telego.Message{MessageID: c.lastID}, nil
}

func (c *chat) EditMessageText(_ context.Context, p *telego.EditMessageTextParams) (*telego.Message, error) {
	m := c.messages[p.MessageID]
	m.text, m.keyboard = p.Text, p.ReplyMarkup
	m.edits++
	return &telego.Message{MessageID: p.MessageID}, nil
}

func (c *chat) AnswerCallbackQuery(_ context.Context, p *telego.AnswerCallbackQueryParams) error {
	c.answers = append(c.answers, p.Text)
	return nil
}

func newChat(t *testing.T) *chat {
	return newChatWith(t, Config{Username: "plant_bot", ChatID: groupID, UserIDs: []int64{bruno.ID, ana.ID}})
}

func newChatWith(t *testing.T, cfg Config) *chat {
	t.Helper()
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "plants.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	c := &chat{
		t:        t,
		now:      time.Date(2026, 12, 30, 8, 0, 0, 0, saoPaulo),
		messages: map[int]*sentMessage{},
	}
	if err := store.Seed(t.Context(), seed.Plants, c.now); err != nil {
		t.Fatal(err)
	}
	c.care = care.NewService(store, saoPaulo, func() time.Time { return c.now })
	cfg.Now = func() time.Time { return c.now }
	c.bot = New(c, c.care, cfg, slog.New(slog.DiscardHandler))
	return c
}

func (c *chat) last() *sentMessage {
	c.t.Helper()
	if c.lastID == 0 {
		c.t.Fatal("the bot sent nothing")
	}
	return c.messages[c.lastID]
}

// says delivers a group message and returns the bot's latest one.
func (c *chat) says(user telego.User, text string) *sentMessage {
	c.t.Helper()
	c.deliver(&telego.Message{MessageID: 5000, From: &user, Chat: telego.Chat{ID: groupID}, Text: text})
	return c.last()
}

func (c *chat) deliver(msg *telego.Message) {
	c.bot.handleUpdate(c.t.Context(), telego.Update{Message: msg})
}

// taps presses the button labeled label on the bot's latest message.
func (c *chat) taps(user telego.User, label string) *sentMessage {
	c.t.Helper()
	id := c.lastID
	c.press(user, id, c.last().keyboard, c.data(id, label))
	return c.last()
}

func (c *chat) data(messageID int, label string) string {
	c.t.Helper()
	keyboard := c.messages[messageID].keyboard
	if keyboard != nil {
		for _, row := range keyboard.InlineKeyboard {
			for _, b := range row {
				if b.Text == label {
					return b.CallbackData
				}
			}
		}
	}
	c.t.Fatalf("no button %q on message %q with buttons %v", label, c.messages[messageID].text, labels(keyboard))
	return ""
}

func (c *chat) press(user telego.User, messageID int, keyboard *telego.InlineKeyboardMarkup, data string) {
	c.bot.handleUpdate(c.t.Context(), telego.Update{CallbackQuery: &telego.CallbackQuery{
		ID: "q", From: user, Data: data,
		Message: &telego.Message{MessageID: messageID, Date: 1, Chat: telego.Chat{ID: groupID}, ReplyMarkup: keyboard},
	}})
}

func labels(keyboard *telego.InlineKeyboardMarkup) []string {
	if keyboard == nil {
		return nil
	}
	var texts []string
	for _, row := range keyboard.InlineKeyboard {
		for _, b := range row {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

func (m *sentMessage) expect(t *testing.T, fragments ...string) {
	t.Helper()
	for _, f := range fragments {
		if !strings.Contains(m.text, f) {
			t.Errorf("message lacks %q:\n%s", f, m.text)
		}
	}
}

func (c *chat) expectAnswer(want string) {
	c.t.Helper()
	if len(c.answers) == 0 || c.answers[len(c.answers)-1] != want {
		c.t.Errorf("callback answers %q, want the last to be %q", c.answers, want)
	}
}

func TestReminderFlow(t *testing.T) {
	c := newChat(t)
	tasks, err := c.care.Pending(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.bot.SendReminder(t.Context(), tasks); err != nil {
		t.Fatal(err)
	}
	m := c.last()
	want := "Bom dia! Para conferir hoje:\n\n" +
		"<b>Alecrim</b>\nRegar só com a terra seca até uns 3 cm de fundo. Molhar bem e esvaziar o pratinho.\n\n" +
		"<b>Lavanda</b>\nRegar só com a terra seca, na base, sem molhar folhas e flores.\n\n" +
		"<b>Gardênia</b> (1 dia de atraso)\nManter a terra levemente úmida: regar quando a superfície começar a secar, sem encharcar.\n\n" +
		"<b>Ráfia</b>\nRegar quando os 2 cm de cima da terra estiverem secos.\n\n" +
		"Toque na terra antes de regar."
	if m.text != want {
		t.Errorf("reminder:\n%s\nwant:\n%s", m.text, want)
	}

	c.taps(bruno, "Gardênia: reguei")
	c.expectAnswer("Registrado.")
	m.expect(t, "<b>Gardênia</b>: regada por Bruno", "<b>Lavanda</b>\n")
	if c.lastID != 1 || m.edits != 1 {
		t.Errorf("the bot should edit the reminder instead of sending: %d messages, %d edits", c.lastID, m.edits)
	}

	c.taps(ana, "Desfazer: Gardênia")
	c.expectAnswer("Desfeito.")
	m.expect(t, "<b>Gardênia</b> (1 dia de atraso)")
	c.data(1, "Gardênia: reguei")
}

func TestTwoPeopleTappingTheSameSnapshot(t *testing.T) {
	c := newChat(t)
	m := c.says(bruno, "/hoje")
	before := m.keyboard
	gardenia, lavender := c.data(1, "Gardênia: reguei"), c.data(1, "Lavanda: reguei")

	// Both taps carry the keyboard as it was before either of them.
	c.press(bruno, 1, before, gardenia)
	c.press(ana, 1, before, lavender)
	m.expect(t, "<b>Gardênia</b>: regada por Bruno", "<b>Lavanda</b>: regada por Ana")

	c.press(ana, 1, before, gardenia)
	c.expectAnswer("Já registrado hoje por Bruno.")
}

func TestOldButtonsRecordTheDayOfTheTap(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/hoje")
	c.now = c.now.AddDate(0, 0, 3)
	c.taps(bruno, "Lavanda: reguei")
	history, err := c.care.History(t.Context(), "lavanda")
	if err != nil {
		t.Fatal(err)
	}
	if want := plant.NewDate(2027, time.January, 2); history[0].Date != want {
		t.Errorf("recorded on %s, want %s", history[0].Date, want)
	}
}

func TestTapOnAnInaccessibleMessage(t *testing.T) {
	c := newChat(t)
	c.bot.handleUpdate(t.Context(), telego.Update{CallbackQuery: &telego.CallbackQuery{
		ID: "q", From: bruno, Data: "water:gardenia",
		Message: &telego.InaccessibleMessage{MessageID: 7, Chat: telego.Chat{ID: groupID}},
	}})
	c.last().expect(t, "<b>Gardênia</b>: regada por Bruno")
	c.data(1, "Desfazer: Gardênia")
}

func TestPruningButtons(t *testing.T) {
	c := newChat(t)
	c.now = time.Date(2027, 1, 28, 8, 0, 0, 0, saoPaulo)
	m := c.says(bruno, "/hoje")
	m.expect(t, "<b>Alecrim</b>: hora de podar (2 dias de atraso)\nCortar as pontas verdes")
	c.taps(ana, "Adiar 7 dias")
	m.expect(t, "<b>Alecrim</b>: poda adiada para 04/02 por Ana")
	c.data(1, "Alecrim: reguei") // the soil check of the same plant stays open
}

func TestOutsidersAreIgnored(t *testing.T) {
	c := newChat(t)
	c.deliver(&telego.Message{From: &stranger, Chat: telego.Chat{ID: groupID}, Text: "/hoje"})
	c.deliver(&telego.Message{From: &bruno, Chat: telego.Chat{ID: 1}, Text: "/hoje"})
	c.press(stranger, 1, nil, "water:gardenia")
	c.bot.handleUpdate(t.Context(), telego.Update{CallbackQuery: &telego.CallbackQuery{
		From: bruno, Data: "water:gardenia", Message: &telego.Message{Date: 1, Chat: telego.Chat{ID: 1}},
	}})
	if c.lastID != 0 || len(c.answers) != 0 {
		t.Errorf("the bot answered outsiders: %v, %v", c.messages, c.answers)
	}
	if history, err := c.care.History(t.Context(), "gardenia"); err != nil || len(history) != 1 {
		t.Errorf("an outsider recorded a care: %+v, %v", history, err)
	}
}

func TestSetupModeOnlyAnswersID(t *testing.T) {
	for name, cfg := range map[string]Config{
		"nothing set": {Username: "plant_bot"},
		"no users":    {Username: "plant_bot", ChatID: groupID},
		"no chat":     {Username: "plant_bot", UserIDs: []int64{bruno.ID}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newChatWith(t, cfg)
			c.deliver(&telego.Message{From: &bruno, Chat: telego.Chat{ID: groupID}, Text: "/hoje"})
			c.press(bruno, 1, nil, "water:gardenia")
			if c.lastID != 0 {
				t.Fatalf("answered during setup: %q", c.last().text)
			}
			m := c.says(stranger, "/id@plant_bot")
			m.expect(t, "Chat: -100", "Eve: 3")
			if m.chatID != groupID {
				t.Errorf("sent to chat %d", m.chatID)
			}
		})
	}
}

func TestParseCommand(t *testing.T) {
	b := &Bot{cfg: Config{Username: "plant_bot"}}
	tests := []struct {
		text, name, args string
		ok               bool
	}{
		{"/regar lavanda ontem", "regar", "lavanda ontem", true},
		{"/Regar@Plant_Bot  lavanda", "regar", "lavanda", true},
		{"/regar@other_bot lavanda", "", "", false},
		{"bom dia", "", "", false},
		{"/", "", "", false},
	}
	for _, tt := range tests {
		name, args, ok := b.parseCommand(tt.text)
		if name != tt.name || args != tt.args || ok != tt.ok {
			t.Errorf("parseCommand(%q) = %q, %q, %t", tt.text, name, args, ok)
		}
	}
}

func TestReminderReportsTelegramsWait(t *testing.T) {
	c := newChat(t)
	c.sendErr = &telegoapi.Error{ErrorCode: 429, Parameters: &telegoapi.ResponseParameters{RetryAfter: 17}}
	err := c.bot.SendReminder(t.Context(), nil)
	limited, ok := err.(interface{ RetryAfter() time.Duration })
	if !ok || limited.RetryAfter() != 17*time.Second {
		t.Errorf("got %v", err)
	}
}

func TestNamesAreEscaped(t *testing.T) {
	c := newChat(t)
	if _, err := c.care.AddPlant(t.Context(), care.NewPlant{Name: "Rosa <3 & cia", WarmDays: 5, CoolDays: 9}, plant.User{}); err != nil {
		t.Fatal(err)
	}
	c.says(bruno, "/hoje").expect(t, "<b>Rosa &lt;3 &amp; cia</b>")
}

func TestLongTaskListDropsTheTips(t *testing.T) {
	var tasks []care.Task
	for range 30 {
		tasks = append(tasks, care.Task{Plant: plant.Plant{Name: "Planta", Tips: plant.Tips{Water: strings.Repeat("á", 200)}}})
	}
	m := taskMessage("Oi", tasks, 0)
	if strings.Contains(m.html, "á") || len(m.buttons) != 30 {
		t.Errorf("got %d bytes and %d rows", len(m.html), len(m.buttons))
	}
}

func TestParseDate(t *testing.T) {
	today := plant.NewDate(2027, time.January, 5)
	tests := map[string]string{
		"hoje": "2027-01-05", "ontem": "2027-01-04", "Ontem": "2027-01-04",
		"28/12": "2026-12-28", "05/01": "2027-01-05", "5/1": "2027-01-05", "06/01": "2026-01-06",
		"28/12/2026": "2026-12-28", "06/01/2027": "2027-01-06", "29/02": "2024-02-29",
	}
	for text, want := range tests {
		if got, err := parseDate(text, today); err != nil || got.String() != want {
			t.Errorf("parseDate(%q) = %s, %v; want %s", text, got, err, want)
		}
	}
	for _, text := range []string{"", "lavanda", "31/02", "00/01", "10/13", "29/02/2026", "1/1/26"} {
		if got, err := parseDate(text, today); err == nil {
			t.Errorf("parseDate(%q) = %s, want an error", text, got)
		}
	}
}

func TestMenuCommandsAreValid(t *testing.T) {
	c := newChat(t)
	var names []string
	for _, cmd := range c.bot.MenuCommands() {
		if cmd.Description == "" || strings.Trim(cmd.Command, "abcdefghijklmnopqrstuvwxyz") != "" {
			t.Errorf("Telegram would refuse %+v", cmd)
		}
		names = append(names, cmd.Command)
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != len(c.bot.commands) {
		t.Error("repeated command")
	}
}
