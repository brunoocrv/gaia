package telegram

import (
	"context"
	"crypto/rand"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mymmrac/telego"

	"gaia/internal/care"
	"gaia/internal/plant"
)

const draftLifetime = 10 * time.Minute

// wateringProfiles are starting points; /intervalo and /dica adjust them later.
var wateringProfiles = []struct {
	label      string
	warm, cool int
	examples   string
	tip        string
}{
	{"Gosta de umidade", 2, 4, "samambaia, gardênia", "Regar quando a superfície da terra começar a secar."},
	{"Rega média", 5, 9, "jiboia, ráfia", "Regar quando os 3 cm de cima da terra estiverem secos."},
	{"Prefere secar", 7, 14, "zamioculca", "Regar só com a terra seca até a metade do vaso."},
	{"Suculenta ou cacto", 15, 30, "espada-de-são-jorge", "Regar só com a terra seca até o fundo."},
}

var pruningChoices = []int{60, 90, 180, 365}

// step is the question a draft is waiting on. It travels in the callback data so
// that a second tap on an old button cannot answer the next question.
type step string

const (
	stepName        step = "name"
	stepProfile     step = "profile"
	stepDays        step = "days"
	stepPruning     step = "pruning"
	stepLastWatered step = "watered"
	stepSummary     step = "summary"
)

// Choices offered by the buttons. The others are list positions or numbers of days.
const (
	choiceNone      = "none"
	choiceCancel    = "cancel"
	choiceCustom    = "custom"
	choiceToday     = "today"
	choiceYesterday = "yesterday"
	choiceUnknown   = "unknown"
	choiceSave      = "save"
)

// draft is a plant being registered. It lives in memory and belongs to the
// person who started it.
type draft struct {
	id        string
	owner     plant.User
	commandID int // the /nova message, which text prompts reply to
	messageID int // the bot message with the current question; 0 to send a new one
	step      step
	lastUsed  time.Time
	plant     care.NewPlant
}

func (b *Bot) startRegistration(ctx context.Context, msg *telego.Message, args string) error {
	d := &draft{
		id:        rand.Text()[:10],
		owner:     userOf(msg.From),
		commandID: msg.MessageID,
		lastUsed:  b.cfg.Now(),
	}
	b.drafts[d.owner.ID] = d
	if args != "" {
		return b.receiveName(ctx, d, args)
	}
	return b.askName(ctx, d, "")
}

func (b *Bot) cancelRegistration(ctx context.Context, msg *telego.Message, _ string) error {
	if b.activeDraft(msg.From.ID) == nil {
		return b.say(ctx, "Nenhum cadastro em andamento.")
	}
	delete(b.drafts, msg.From.ID)
	return b.say(ctx, "Cadastro cancelado.")
}

// activeDraft returns the user's draft, dropping it if it has expired.
func (b *Bot) activeDraft(userID int64) *draft {
	d := b.drafts[userID]
	if d != nil && b.cfg.Now().Sub(d.lastUsed) >= draftLifetime {
		delete(b.drafts, userID)
		return nil
	}
	return d
}

// handleReply takes the text answers, which must reply to the bot's question.
func (b *Bot) handleReply(ctx context.Context, msg *telego.Message) error {
	d := b.drafts[msg.From.ID]
	if d == nil || msg.ReplyToMessage == nil || msg.ReplyToMessage.MessageID != d.messageID {
		return nil
	}
	if b.activeDraft(msg.From.ID) == nil {
		return b.say(ctx, "Esse cadastro expirou. Comece de novo com /nova.")
	}
	d.lastUsed = b.cfg.Now()
	switch d.step {
	case stepName:
		return b.receiveName(ctx, d, msg.Text)
	case stepDays:
		return b.receiveDays(ctx, d, msg.Text)
	default:
		return nil
	}
}

func (b *Bot) receiveName(ctx context.Context, d *draft, text string) error {
	name := capitalize(strings.Join(strings.Fields(text), " "))
	if err := b.care.CheckName(ctx, name); err != nil {
		return b.askName(ctx, d, b.explain(err))
	}
	d.plant.Name = name
	d.messageID = 0
	return b.askProfile(ctx, d)
}

func capitalize(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[size:]
}

func (b *Bot) receiveDays(ctx context.Context, d *draft, text string) error {
	fields := strings.Fields(text)
	if len(fields) == 2 {
		warm, warmErr := strconv.Atoi(fields[0])
		cool, coolErr := strconv.Atoi(fields[1])
		if warmErr == nil && coolErr == nil && care.ValidInterval(warm) && care.ValidInterval(cool) {
			d.plant.WarmDays, d.plant.CoolDays = warm, cool
			d.messageID = 0
			return b.askPruning(ctx, d)
		}
	}
	return b.askDays(ctx, d, "Não entendi.")
}

func (b *Bot) draftByID(id string) *draft {
	for _, d := range b.drafts {
		if d.id == id {
			return d
		}
	}
	return nil
}

// tapRegistration handles the buttons, whose argument reads draft:step:choice.
func (b *Bot) tapRegistration(ctx context.Context, query *telego.CallbackQuery, arg string) error {
	id, rest, _ := strings.Cut(arg, ":")
	tapped, choice, _ := strings.Cut(rest, ":")

	d := b.draftByID(id)
	if d != nil && d.owner.ID != query.From.ID {
		b.answer(ctx, query, "Só "+d.owner.Name+" pode responder a este cadastro.")
		return nil
	}
	if d == nil || b.activeDraft(query.From.ID) == nil {
		b.answer(ctx, query, "Esse cadastro não vale mais. Comece de novo com /nova.")
		return nil
	}
	if d.step != step(tapped) {
		b.answer(ctx, query, "")
		return nil
	}
	d.lastUsed = b.cfg.Now()
	if d.step == stepSummary && choice == choiceSave {
		return b.saveDraft(ctx, query, d)
	}
	b.answer(ctx, query, "")
	if choice == choiceCancel {
		delete(b.drafts, d.owner.ID)
		return b.show(ctx, d, message{html: "Cadastro cancelado."})
	}
	switch d.step {
	case stepProfile:
		return b.chooseProfile(ctx, d, choice)
	case stepPruning:
		return b.choosePruning(ctx, d, choice)
	case stepLastWatered:
		return b.chooseLastWatered(ctx, d, choice)
	default:
		return nil
	}
}

func (b *Bot) chooseProfile(ctx context.Context, d *draft, choice string) error {
	if choice == choiceCustom {
		// The answer is a text, which needs a new message; retire this one.
		if err := b.show(ctx, d, message{html: d.title() + "\nDias de rega: escolher"}); err != nil {
			return err
		}
		return b.askDays(ctx, d, "")
	}
	i, err := strconv.Atoi(choice)
	if err != nil || i < 0 || i >= len(wateringProfiles) {
		return nil
	}
	profile := wateringProfiles[i]
	d.plant.WarmDays, d.plant.CoolDays = profile.warm, profile.cool
	d.plant.Tips.Water = profile.tip
	return b.askPruning(ctx, d)
}

func (b *Bot) choosePruning(ctx context.Context, d *draft, choice string) error {
	if choice != choiceNone {
		days, err := strconv.Atoi(choice)
		if err != nil || !slices.Contains(pruningChoices, days) {
			return nil
		}
		d.plant.PruningDays = days
	}
	return b.askLastWatered(ctx, d)
}

func (b *Bot) chooseLastWatered(ctx context.Context, d *draft, choice string) error {
	today := b.care.Today()
	switch choice {
	case choiceToday:
		d.plant.LastWatered = new(today)
	case choiceYesterday:
		d.plant.LastWatered = new(today.AddDays(-1))
	default:
		d.plant.LastWatered = nil
	}
	return b.showSummary(ctx, d)
}

func (b *Bot) saveDraft(ctx context.Context, query *telego.CallbackQuery, d *draft) error {
	p, err := b.care.AddPlant(ctx, d.plant, d.owner)
	if err != nil { // the draft stays, so Save can be tapped again
		b.answer(ctx, query, b.explain(err))
		return nil
	}
	delete(b.drafts, d.owner.ID)
	b.answer(ctx, query, "Salva.")
	return b.show(ctx, d, message{html: bold(p.Name) + " entrou na rotina. Veja as datas em /plantas."})
}

// show puts m in the draft's current message, or in a new one if it has none.
func (b *Bot) show(ctx context.Context, d *draft, m message) error {
	if d.messageID != 0 {
		return b.edit(ctx, d.messageID, m)
	}
	id, err := b.send(ctx, m)
	if err != nil {
		return err
	}
	d.messageID = id
	return nil
}

// prompt asks for a text answer, which always takes a new message.
func (b *Bot) prompt(ctx context.Context, d *draft, text string) error {
	d.messageID = 0
	return b.show(ctx, d, message{html: text, promptFor: d.commandID})
}

func (b *Bot) askName(ctx context.Context, d *draft, notice string) error {
	d.step = stepName
	return b.prompt(ctx, d, withNotice(notice, "Qual é o nome da planta? Responda a esta mensagem."))
}

func (b *Bot) askDays(ctx context.Context, d *draft, notice string) error {
	d.step = stepDays
	return b.prompt(ctx, d, withNotice(notice, fmt.Sprintf(
		"De quantos em quantos dias conferir a terra? Responda com dois números de 1 a %d, no calor e no frio. Exemplo: 5 9",
		plant.MaxIntervalDays)))
}

func (b *Bot) askProfile(ctx context.Context, d *draft) error {
	d.step = stepProfile
	var m message
	lines := []string{d.title(), "Como ela gosta da rega?", ""}
	for i, p := range wateringProfiles {
		lines = append(lines, p.label+": "+p.examples)
		m.buttons = append(m.buttons, d.row(fmt.Sprintf("%s (%d e %d dias)", p.label, p.warm, p.cool), strconv.Itoa(i)))
	}
	lines = append(lines, "", "Os dias são os do calor e os do frio.")
	m.buttons = append(m.buttons, d.row("Escolher os dias", choiceCustom))
	m.html = strings.Join(lines, "\n")
	return b.show(ctx, d, m)
}

func (b *Bot) askPruning(ctx context.Context, d *draft) error {
	d.step = stepPruning
	m := message{html: d.title() + "\nDe quanto em quanto tempo podar?"}
	var choices []telego.InlineKeyboardButton
	for _, days := range pruningChoices {
		choices = append(choices, d.button(fmt.Sprintf("%d dias", days), strconv.Itoa(days)))
	}
	m.buttons = append(m.buttons, choices[:2], choices[2:], d.row("Sem lembrete", choiceNone))
	return b.show(ctx, d, m)
}

func (b *Bot) askLastWatered(ctx context.Context, d *draft) error {
	d.step = stepLastWatered
	return b.show(ctx, d, message{
		html: d.title() + "\nQuando foi a última rega?",
		buttons: [][]telego.InlineKeyboardButton{{
			d.button("Hoje", choiceToday), d.button("Ontem", choiceYesterday), d.button("Não sei", choiceUnknown),
		}},
	})
}

func (b *Bot) showSummary(ctx context.Context, d *draft) error {
	d.step = stepSummary
	watered := "não sei"
	if d.plant.LastWatered != nil {
		watered = formatDate(*d.plant.LastWatered, b.care.Today())
	}
	return b.show(ctx, d, message{
		html: d.describe(watered),
		buttons: [][]telego.InlineKeyboardButton{{
			d.button("Salvar", choiceSave), d.button("Cancelar", choiceCancel),
		}},
	})
}

func (d *draft) button(text, choice string) telego.InlineKeyboardButton {
	return button(text, verbNew, d.id+":"+string(d.step)+":"+choice)
}

func (d *draft) row(text, choice string) []telego.InlineKeyboardButton {
	return []telego.InlineKeyboardButton{d.button(text, choice)}
}

func (d *draft) title() string { return bold(d.plant.Name) }

// describe lists what will be saved.
func (d *draft) describe(lastWatered string) string {
	pruning := "sem lembrete"
	if d.plant.PruningDays > 0 {
		pruning = everyDays(d.plant.PruningDays)
	}
	lines := []string{
		d.title(), "",
		"Conferir a terra: " + intervalText(d.plant.WarmDays, d.plant.CoolDays),
		"Podar: " + pruning,
		"Última rega: " + lastWatered,
	}
	if tips := tipLines(d.plant.Tips); len(tips) > 0 {
		lines = append(lines, "")
		lines = append(lines, tips...)
	}
	return strings.Join(lines, "\n")
}

func withNotice(notice, text string) string {
	if notice == "" {
		return text
	}
	return html.EscapeString(notice) + "\n\n" + text
}
