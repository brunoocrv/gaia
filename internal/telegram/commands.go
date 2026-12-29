package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"

	"github.com/mymmrac/telego"
)

type command struct {
	name  string
	args  string // shown after the name in /ajuda
	about string
	run   func(ctx context.Context, msg *telego.Message, args string) error
}

func (b *Bot) commandList() []command {
	return []command{
		{"hoje", "", "Mostra o que está pendente", b.showToday},
		{"plantas", "", "Lista as próximas datas de cada planta", b.showPlants},
		{"id", "", "Mostra o ID do chat e o seu", b.showIDs},
		{"ajuda", "", "Lista os comandos", b.showHelp},
	}
}

// MenuCommands returns the commands for Telegram's own menu.
func (b *Bot) MenuCommands() []telego.BotCommand {
	menu := make([]telego.BotCommand, len(b.commands))
	for i, c := range b.commands {
		menu[i] = telego.BotCommand{Command: c.name, Description: c.about}
	}
	return menu
}

func (b *Bot) showHelp(ctx context.Context, _ *telego.Message, _ string) error {
	lines := make([]string, len(b.commands))
	for i, c := range b.commands {
		lines[i] = strings.TrimSpace("/"+c.name+" "+html.EscapeString(c.args)) + "\n" + c.about
	}
	return b.say(ctx, strings.Join(lines, "\n\n"))
}

// showIDs also runs during setup, when the configured chat is still unknown.
func (b *Bot) showIDs(ctx context.Context, msg *telego.Message, _ string) error {
	_, err := b.api.SendMessage(ctx, &telego.SendMessageParams{
		ChatID: telego.ChatID{ID: msg.Chat.ID},
		Text:   fmt.Sprintf("Chat: %d\n%s: %d", msg.Chat.ID, msg.From.FirstName, msg.From.ID),
	})
	return err
}

func (b *Bot) showToday(ctx context.Context, _ *telego.Message, _ string) error {
	tasks, err := b.care.Pending(ctx)
	if err != nil {
		return b.fail(ctx, err)
	}
	if len(tasks) == 0 {
		return b.say(ctx, "Nada pendente hoje.")
	}
	_, err = b.send(ctx, taskMessage("Para conferir hoje:", tasks, b.care.Today()))
	return err
}

func (b *Bot) showPlants(ctx context.Context, _ *telego.Message, _ string) error {
	statuses, err := b.care.Statuses(ctx)
	if err != nil {
		return b.fail(ctx, err)
	}
	return b.say(ctx, statusText(statuses, b.care.Today()))
}
