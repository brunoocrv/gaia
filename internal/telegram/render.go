package telegram

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mymmrac/telego"

	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

const maxMessageLength = 4096

// Verbs of the callback data, which reads verb:argument. Care buttons use the
// action's own name as the verb.
const (
	verbUndo    = "undo"
	verbArchive = "archive"
	verbKeep    = "keep"
	verbNew     = "new"
)

func button(text, verb, arg string) telego.InlineKeyboardButton {
	return telego.InlineKeyboardButton{Text: text, CallbackData: verb + ":" + arg}
}

// taskMessage lists tasks, with one row of buttons for each. taskRefs reads the
// tasks back from those buttons.
func taskMessage(header string, tasks []care.Task, today plant.Date) message {
	m := message{html: taskText(header, tasks, today, true)}
	if utf8.RuneCountInString(m.html) > maxMessageLength {
		m.html = taskText(header, tasks, today, false)
	}
	for _, task := range tasks {
		m.buttons = append(m.buttons, taskButtons(task))
	}
	return m
}

// taskText leaves out the header and footer when everything is done.
func taskText(header string, tasks []care.Task, today plant.Date, withTips bool) string {
	var (
		sections   []string
		open       bool
		checksSoil bool
	)
	for _, task := range tasks {
		if task.Done != nil {
			sections = append(sections, bold(task.Plant.Name)+": "+describeCare(*task.Done, today))
			continue
		}
		open = true
		title, tip := bold(task.Plant.Name), task.Plant.Tips.Water
		if task.Kind == plant.PruningTask {
			title += ": hora de podar"
			tip = task.Plant.Tips.Pruning
		} else {
			checksSoil = true
		}
		title += lateness(task.DaysLate)
		if withTips && tip != "" {
			title += "\n" + html.EscapeString(tip)
		}
		sections = append(sections, title)
	}
	if open {
		sections = append([]string{header}, sections...)
	}
	if checksSoil {
		sections = append(sections, "Toque na terra antes de regar.")
	}
	return strings.Join(sections, "\n\n")
}

func taskButtons(task care.Task) []telego.InlineKeyboardButton {
	name, id := task.Plant.Name, task.Plant.ID
	switch {
	case task.Done != nil:
		return []telego.InlineKeyboardButton{
			button("Desfazer: "+name, verbUndo, strconv.FormatInt(task.Done.ID, 10)),
		}
	case task.Kind == plant.PruningTask:
		return []telego.InlineKeyboardButton{
			button(name+": podei", string(plant.Prune), id),
			button(fmt.Sprintf("Adiar %d dias", plant.PostponeDays), string(plant.PostponePruning), id),
		}
	default:
		return []telego.InlineKeyboardButton{
			button(name+": reguei", string(plant.Water), id),
			button("Ainda úmida", string(plant.StillMoist), id),
		}
	}
}

// taskRefs recovers the tasks of a message sent by taskMessage. Reading them
// from the message keeps old buttons working after a restart.
func taskRefs(keyboard *telego.InlineKeyboardMarkup) []care.TaskRef {
	if keyboard == nil {
		return nil
	}
	var refs []care.TaskRef
	for _, row := range keyboard.InlineKeyboard {
		if len(row) == 0 {
			continue
		}
		verb, arg, _ := strings.Cut(row[0].CallbackData, ":")
		switch verb {
		case verbUndo:
			if id, err := strconv.ParseInt(arg, 10, 64); err == nil {
				refs = append(refs, care.TaskRef{CareID: id})
			}
		case string(plant.Water), string(plant.Prune):
			refs = append(refs, care.TaskRef{PlantID: arg, Kind: plant.Action(verb).Kind()})
		}
	}
	return refs
}

func describeCare(c plant.Care, today plant.Date) string {
	by := ""
	if c.By.Name != "" {
		by = " por " + html.EscapeString(c.By.Name)
	}
	on := ""
	if c.Date != today {
		on = " em " + formatDate(c.Date, today)
	}
	switch c.Action {
	case plant.Water:
		return "regada" + by + on
	case plant.StillMoist:
		return "ainda úmida, conferida" + by + on
	case plant.Prune:
		return "podada" + by + on
	case plant.PostponePruning:
		return fmt.Sprintf("poda adiada para %s", formatDate(c.Date.AddDays(plant.PostponeDays), today)) + by
	default:
		return string(c.Action) + by + on
	}
}

func lateness(days int) string {
	switch days {
	case 0:
		return ""
	case 1:
		return " (1 dia de atraso)"
	default:
		return fmt.Sprintf(" (%d dias de atraso)", days)
	}
}

func statusText(statuses []care.Status, today plant.Date) string {
	if len(statuses) == 0 {
		return "Nenhuma planta na rotina. Cadastre com /nova."
	}
	due := func(d plant.Date) string {
		if d == today {
			return "hoje"
		}
		return formatDate(d, today) + lateness(max(0, int(today-d)))
	}
	sections := make([]string, len(statuses))
	for i, st := range statuses {
		pruning := "sem lembrete"
		if st.Plant.Pruning != nil {
			pruning = due(st.Plant.Pruning.Next)
		}
		sections[i] = fmt.Sprintf("%s\nConferir a terra: %s\nPoda: %s", bold(st.Plant.Name), due(st.NextCheck), pruning)
	}
	return strings.Join(sections, "\n\n")
}

func historyText(entries []care.HistoryEntry, today plant.Date) string {
	lines := make([]string, len(entries))
	for i, e := range entries {
		by := ""
		if e.By.Name != "" {
			by = " (" + html.EscapeString(e.By.Name) + ")"
		}
		lines[i] = fmt.Sprintf("%s  %s: %s%s", formatDate(e.Date, today), bold(e.PlantName), actionName(e.Action), by)
	}
	return strings.Join(lines, "\n")
}

func actionName(a plant.Action) string {
	switch a {
	case plant.Water:
		return "rega"
	case plant.StillMoist:
		return "terra ainda úmida"
	case plant.Prune:
		return "poda"
	case plant.PostponePruning:
		return "poda adiada"
	default:
		return string(a)
	}
}

func intervalText(warmDays, coolDays int) string {
	return everyDays(warmDays) + " no calor e " + everyDays(coolDays) + " no frio"
}

func everyDays(n int) string {
	if n == 1 {
		return "todo dia"
	}
	return fmt.Sprintf("a cada %d dias", n)
}

func titleText(name, scientificName string) string {
	if scientificName == "" {
		return bold(name)
	}
	return bold(name) + " (<i>" + html.EscapeString(scientificName) + "</i>)"
}

func tipLines(tips plant.Tips) []string {
	var lines []string
	for _, tip := range []struct{ topic, text string }{
		{"Rega", tips.Water}, {"Poda", tips.Pruning}, {"Luz", tips.Light},
	} {
		if tip.text != "" {
			lines = append(lines, tip.topic+": "+html.EscapeString(tip.text))
		}
	}
	return lines
}

func tipsText(p plant.Plant) string {
	lines := append([]string{titleText(p.Name, p.ScientificName)}, tipLines(p.Tips)...)
	if len(lines) == 1 {
		lines = append(lines, "Sem dicas ainda. Escreva uma com /dica "+html.EscapeString(p.Name)+" rega e o texto.")
	}
	if p.Warning != "" {
		lines = append(lines, "", html.EscapeString(p.Warning))
	}
	return strings.Join(lines, "\n")
}

func bold(s string) string { return "<b>" + html.EscapeString(s) + "</b>" }
