package telegram

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"

	"gaia/internal/care"
	"gaia/internal/plant"
)

// replies answers the bot's latest message with text.
func (c *chat) replies(user telego.User, text string) *sentMessage {
	c.t.Helper()
	if !c.last().forceReply {
		c.t.Fatalf("the bot is not waiting for a text: %q", c.last().text)
	}
	c.deliver(&telego.Message{
		MessageID: 5001, From: &user, Chat: telego.Chat{ID: groupID}, Text: text,
		ReplyToMessage: &telego.Message{MessageID: c.lastID},
	})
	return c.last()
}

func (c *chat) find(name string) plant.Plant {
	c.t.Helper()
	p, err := c.care.Find(c.t.Context(), name)
	if err != nil {
		c.t.Fatalf("find %s: %v", name, err)
	}
	return p
}

func (c *chat) expectAbsent(name string) {
	c.t.Helper()
	if _, err := c.care.Find(c.t.Context(), name); !errors.Is(err, care.ErrPlantNotFound) {
		c.t.Errorf("%s should not be registered: %v", name, err)
	}
}

func TestManualRegistration(t *testing.T) {
	c := newChat(t)
	c.says(ana, "/nova").expect(t, "Qual é o nome da planta?")
	c.replies(ana, "  zamioculca ").expect(t, "<b>Zamioculca</b>", "Como ela gosta da rega?")
	c.taps(ana, "Prefere secar (7 e 14 dias)").expect(t, "podar?")
	c.taps(ana, "180 dias").expect(t, "última rega?")
	c.taps(ana, "Ontem").expect(t, "a cada 7 dias no calor e a cada 14 dias no frio", "Podar: a cada 180 dias", "Última rega: 29/12")
	c.expectAbsent("zamioculca")

	id, keyboard, data := c.lastID, c.last().keyboard, c.data(c.lastID, "Salvar")
	c.press(ana, id, keyboard, data)
	c.last().expect(t, "entrou na rotina")
	c.press(ana, id, keyboard, data) // the second tap finds no draft
	c.expectAnswer("Esse cadastro não vale mais. Comece de novo com /nova.")

	p := c.find("zamioculca")
	if p.Tips.Water != "Regar só com a terra seca até a metade do vaso." {
		t.Errorf("water tip = %q", p.Tips.Water)
	}
	if p.WarmDays != 7 || p.CoolDays != 14 || p.Pruning.EveryDays != 180 || p.Pruning.Next != plant.NewDate(2027, time.June, 28) {
		t.Errorf("saved %+v with pruning %+v", p, p.Pruning)
	}
	history, err := c.care.History(t.Context(), p.Slug)
	if err != nil || len(history) != 1 || history[0].By.Name != "Ana" {
		t.Errorf("history = %+v, %v", history, err)
	}
}

func TestRegistrationWithCustomDays(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/nova costela-de-adão")
	c.taps(bruno, "Escolher os dias").expect(t, "dois números")
	c.replies(bruno, "5").expect(t, "Não entendi.")
	c.replies(bruno, "0 9").expect(t, "Não entendi.")
	c.replies(bruno, "6 91").expect(t, "Não entendi.")
	c.replies(bruno, "6 11")
	c.taps(bruno, "Sem lembrete")
	c.taps(bruno, "Não sei").expect(t, "Última rega: não sei", "Podar: sem lembrete")
	c.taps(bruno, "Salvar")

	p := c.find("costela")
	if p.WarmDays != 6 || p.CoolDays != 11 || p.Pruning != nil {
		t.Errorf("saved %+v", p)
	}
	c.says(bruno, "/hoje").expect(t, "Costela de Adão")
}

func TestRegistrationNames(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/nova")
	c.replies(bruno, "LAVANDA").expect(t, "Já existe uma planta chamada Lavanda.", "Qual é o nome")
	c.replies(bruno, strings.Repeat("a", 41)).expect(t, "de 1 a 40 caracteres")
	if _, err := c.care.Archive(t.Context(), "gardenia"); err != nil {
		t.Fatal(err)
	}
	c.replies(bruno, "gardenia").expect(t, "/restaurar Gardênia")
	c.replies(bruno, "Samambaia").expect(t, "Como ela gosta da rega?")
}

func TestRegistrationBelongsToWhoStartedIt(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/nova")
	before := c.lastID
	c.replies(ana, "Samambaia")
	if c.lastID != before {
		t.Errorf("answered someone else's reply: %q", c.last().text)
	}
	c.replies(bruno, "Samambaia")
	c.taps(ana, "Rega média (5 e 9 dias)")
	c.expectAnswer("Só Bruno pode responder a este cadastro.")
	c.last().expect(t, "Como ela gosta da rega?")
}

func TestDoubleTapDoesNotAnswerTheNextQuestion(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/nova Samambaia")
	keyboard, data := c.last().keyboard, c.data(c.lastID, "Escolher os dias")
	c.press(bruno, c.lastID, keyboard, data)
	prompt := c.lastID
	c.press(bruno, c.lastID, keyboard, data)
	if c.lastID != prompt {
		t.Error("the second tap asked again")
	}
}

func TestCancelRegistration(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/cancelar").expect(t, "Nenhum cadastro em andamento.")
	c.says(bruno, "/nova Samambaia")
	c.says(bruno, "/cancelar").expect(t, "Cadastro cancelado.")

	c.says(bruno, "/nova Samambaia")
	c.taps(bruno, "Rega média (5 e 9 dias)")
	c.taps(bruno, "60 dias")
	c.taps(bruno, "Hoje")
	c.taps(bruno, "Cancelar").expect(t, "Cadastro cancelado.")
	c.expectAbsent("samambaia")
}

func TestRegistrationExpires(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/nova")
	c.now = c.now.Add(draftLifetime)
	c.replies(bruno, "Samambaia").expect(t, "Esse cadastro expirou.")

	c.says(bruno, "/nova Samambaia")
	c.now = c.now.Add(draftLifetime)
	c.taps(bruno, "Rega média (5 e 9 dias)")
	c.expectAnswer("Esse cadastro não vale mais. Comece de novo com /nova.")
}
