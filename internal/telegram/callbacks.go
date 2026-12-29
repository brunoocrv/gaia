package telegram

import (
	"context"
	"html"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"

	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

const staleButton = "Esse botão não vale mais."

func (b *Bot) handleCallback(ctx context.Context, query *telego.CallbackQuery) error {
	if query.Message == nil || !b.allowed(query.Message.GetChat().ID, query.From.ID) {
		return nil
	}
	verb, arg, _ := strings.Cut(query.Data, ":")
	switch verb {
	case string(plant.Water), string(plant.StillMoist), string(plant.Prune), string(plant.PostponePruning):
		return b.tapCare(ctx, query, plant.Action(verb), arg)
	case verbUndo:
		return b.tapUndo(ctx, query, arg)
	case verbArchive:
		return b.tapArchive(ctx, query, arg)
	case verbNew:
		return b.tapRegistration(ctx, query, arg)
	case verbKeep:
		b.answer(ctx, query, "")
		return b.edit(ctx, query.Message.GetMessageID(), message{html: "Tudo bem, ela continua na rotina."})
	default:
		b.answer(ctx, query, staleButton)
		return nil
	}
}

// tapCare records an action dated today, however old the message is.
func (b *Bot) tapCare(ctx context.Context, query *telego.CallbackQuery, action plant.Action, plantID string) error {
	c, created, err := b.care.Record(ctx, plantID, action, b.care.Today(), userOf(&query.From))
	if err != nil {
		b.answer(ctx, query, b.explain(err))
		return b.refreshTasks(ctx, query, 0)
	}
	if created {
		b.answer(ctx, query, "Registrado.")
	} else {
		b.answer(ctx, query, "Já registrado hoje por "+c.By.Name+".")
	}
	return b.refreshTasks(ctx, query, c.ID)
}

func (b *Bot) tapUndo(ctx context.Context, query *telego.CallbackQuery, arg string) error {
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		b.answer(ctx, query, staleButton)
		return nil
	}
	if _, err := b.care.Undo(ctx, id); err != nil {
		b.answer(ctx, query, b.explain(err))
		return nil
	}
	b.answer(ctx, query, "Desfeito.")
	return b.refreshTasks(ctx, query, id)
}

// refreshTasks redraws the tapped message from the current records, so two
// people tapping it at once do not overwrite each other. When Telegram no
// longer gives access to the message, the care goes in a new one.
func (b *Bot) refreshTasks(ctx context.Context, query *telego.CallbackQuery, careID int64) error {
	var refs []care.TaskRef
	if original := query.Message.Message(); original != nil {
		refs = taskRefs(original.ReplyMarkup)
	}
	editable := len(refs) > 0
	if !editable {
		if careID == 0 {
			return nil
		}
		refs = []care.TaskRef{{CareID: careID}}
	}
	tasks, err := b.care.Resolve(ctx, refs)
	if err != nil {
		return err
	}
	m := taskMessage("Para conferir hoje:", tasks, b.care.Today())
	if len(tasks) == 0 {
		m.html = "Essas plantas saíram da rotina."
	}
	if editable {
		return b.edit(ctx, query.Message.GetMessageID(), m)
	}
	_, err = b.send(ctx, m)
	return err
}

func (b *Bot) tapArchive(ctx context.Context, query *telego.CallbackQuery, plantID string) error {
	p, err := b.care.Archive(ctx, plantID)
	if err != nil {
		b.answer(ctx, query, b.explain(err))
		return nil
	}
	b.answer(ctx, query, "Arquivada.")
	name := html.EscapeString(p.Name)
	return b.edit(ctx, query.Message.GetMessageID(), message{
		html: "<b>" + name + "</b> saiu da rotina. Para trazer de volta: /restaurar " + name,
	})
}
