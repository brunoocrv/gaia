package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"

	"gaia/internal/care"
	"gaia/internal/plant"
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
		{"regar", "lavanda [data]", "Registra a rega", b.careCommand(plant.Water, "/regar lavanda ontem")},
		{"umida", "lavanda [data]", "Registra que a terra ainda estava úmida", b.careCommand(plant.StillMoist, "/umida lavanda ontem")},
		{"podar", "alecrim [data]", "Registra a poda", b.careCommand(plant.Prune, "/podar alecrim ontem")},
		{"historico", "[planta]", "Mostra os últimos registros", b.showHistory},
		{"intervalo", "lavanda 2 10", "Ajusta os dias de rega, no calor e no frio", b.setIntervals},
		{"dica", "lavanda [rega|poda|luz <texto>]", "Mostra as dicas da planta ou troca uma delas", b.tips},
		{"nova", "[nome]", "Cadastra uma planta, passo a passo", b.startRegistration},
		{"cancelar", "", "Desiste do cadastro em andamento", b.cancelRegistration},
		{"arquivar", "lavanda", "Tira a planta da rotina", b.confirmArchive},
		{"restaurar", "lavanda", "Devolve à rotina uma planta arquivada", b.restore},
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

func (b *Bot) usage(ctx context.Context, example string) error {
	return b.say(ctx, "Use assim: "+html.EscapeString(example))
}

func (b *Bot) careCommand(action plant.Action, example string) func(context.Context, *telego.Message, string) error {
	return func(ctx context.Context, msg *telego.Message, args string) error {
		if args == "" {
			return b.usage(ctx, example)
		}
		name, date, err := splitDate(args, b.care.Today())
		if err != nil {
			return b.fail(ctx, err)
		}
		p, err := b.care.Find(ctx, name)
		if err != nil {
			return b.fail(ctx, err)
		}
		c, created, err := b.care.Record(ctx, p.Slug, action, date, userOf(msg.From))
		if err != nil {
			return b.fail(ctx, err)
		}
		tasks, err := b.care.Resolve(ctx, []care.TaskRef{{CareID: c.ID}})
		if err != nil {
			return b.fail(ctx, err)
		}
		m := taskMessage("", tasks, b.care.Today())
		if !created {
			m.html = "Já estava registrado.\n\n" + m.html
		}
		_, err = b.send(ctx, m)
		return err
	}
}

var looksLikeDate = regexp.MustCompile(`^\d+/`)

// splitDate separates a plant name from the date that may follow it.
func splitDate(args string, today plant.Date) (name string, date plant.Date, err error) {
	fields := strings.Fields(args)
	last := len(fields) - 1
	date, err = parseDate(fields[last], today)
	if err == nil {
		return strings.Join(fields[:last], " "), date, nil
	}
	if looksLikeDate.MatchString(fields[last]) {
		return "", 0, err
	}
	return args, today, nil
}

func (b *Bot) showHistory(ctx context.Context, _ *telego.Message, args string) error {
	plantSlug := ""
	if args != "" {
		p, err := b.care.Find(ctx, args)
		if err != nil {
			return b.fail(ctx, err)
		}
		plantSlug = p.Slug
	}
	entries, err := b.care.History(ctx, plantSlug)
	if err != nil {
		return b.fail(ctx, err)
	}
	if len(entries) == 0 {
		return b.say(ctx, "Nenhum registro ainda.")
	}
	return b.say(ctx, historyText(entries, b.care.Today()))
}

func (b *Bot) setIntervals(ctx context.Context, _ *telego.Message, args string) error {
	fields := strings.Fields(args)
	if len(fields) < 3 {
		return b.usage(ctx, "/intervalo lavanda 2 10")
	}
	n := len(fields) - 2
	warm, warmErr := strconv.Atoi(fields[n])
	cool, coolErr := strconv.Atoi(fields[n+1])
	if warmErr != nil || coolErr != nil {
		return b.usage(ctx, "/intervalo lavanda 2 10")
	}
	p, err := b.care.Find(ctx, strings.Join(fields[:n], " "))
	if err != nil {
		return b.fail(ctx, err)
	}
	if err := b.care.SetIntervals(ctx, p.Slug, warm, cool); err != nil {
		return b.fail(ctx, err)
	}
	return b.say(ctx, bold(p.Name)+": conferir a terra "+intervalText(warm, cool)+".")
}

// tips shows a plant's tips, or replaces one when the name is followed by rega,
// poda or luz and a text.
func (b *Bot) tips(ctx context.Context, _ *telego.Message, args string) error {
	if args == "" {
		return b.usage(ctx, "/dica lavanda")
	}
	fields := strings.Fields(args)
	for i := 1; i < len(fields)-1; i++ {
		topic, text := plant.NameKey(fields[i]), strings.Join(fields[i+1:], " ")
		if topic == "rega" || topic == "poda" || topic == "luz" {
			return b.setTip(ctx, strings.Join(fields[:i], " "), topic, text)
		}
	}
	p, err := b.care.Find(ctx, args)
	if err != nil {
		return b.fail(ctx, err)
	}
	return b.say(ctx, tipsText(p))
}

func (b *Bot) setTip(ctx context.Context, name, topic, text string) error {
	p, err := b.care.Find(ctx, name)
	if err != nil {
		return b.fail(ctx, err)
	}
	switch topic {
	case "rega":
		p.Tips.Water = text
	case "poda":
		p.Tips.Pruning = text
	case "luz":
		p.Tips.Light = text
	}
	if err := b.care.SetTips(ctx, p.Slug, p.Tips); err != nil {
		return b.fail(ctx, err)
	}
	return b.say(ctx, tipsText(p))
}

func (b *Bot) confirmArchive(ctx context.Context, _ *telego.Message, args string) error {
	if args == "" {
		return b.usage(ctx, "/arquivar lavanda")
	}
	p, err := b.care.Find(ctx, args)
	if err != nil {
		return b.fail(ctx, err)
	}
	_, err = b.send(ctx, message{
		html: "Tirar " + bold(p.Name) + " da rotina? O histórico fica guardado.",
		buttons: [][]telego.InlineKeyboardButton{{
			button("Arquivar", verbArchive, p.Slug),
			button("Manter", verbKeep, p.Slug),
		}},
	})
	return err
}

func (b *Bot) restore(ctx context.Context, _ *telego.Message, args string) error {
	if args == "" {
		archived, err := b.care.Archived(ctx)
		if err != nil {
			return b.fail(ctx, err)
		}
		if len(archived) == 0 {
			return b.say(ctx, "Nenhuma planta arquivada.")
		}
		names := make([]string, len(archived))
		for i, p := range archived {
			names[i] = html.EscapeString(p.Name)
		}
		return b.say(ctx, "Arquivadas: "+strings.Join(names, ", ")+".")
	}
	p, err := b.care.FindArchived(ctx, args)
	if errors.Is(err, care.ErrPlantNotFound) {
		return b.say(ctx, "Não encontrei essa planta entre as arquivadas. Veja quais são com /restaurar.")
	}
	if err != nil {
		return b.fail(ctx, err)
	}
	if err := b.care.Restore(ctx, p.Slug); err != nil {
		return b.fail(ctx, err)
	}
	return b.say(ctx, bold(p.Name)+" voltou à rotina.")
}
