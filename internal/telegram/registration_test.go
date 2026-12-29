package telegram

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"

	"plant-bot/internal/advisor"
	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

type fakeAdvisor struct {
	asked   []string
	replies map[string]advisor.Advice
}

func (f *fakeAdvisor) Suggest(_ context.Context, name string) (advisor.Advice, error) {
	f.asked = append(f.asked, name)
	if advice, ok := f.replies[name]; ok {
		return advice, nil
	}
	return advisor.Advice{}, errors.New("no answer in time")
}

func recognized(scientificName string, toxic bool) advisor.Advice {
	return advisor.Advice{Status: advisor.Recognized, Routine: advisor.Routine{
		Species:  advisor.Species{CommonName: "x", ScientificName: scientificName},
		WarmDays: 3, CoolDays: 6, PruningDays: 45,
		Tips:  plant.Tips{Water: "Regar quando a superfície secar.", Light: "Claridade."},
		Toxic: toxic,
	}}
}

func newChatWithAdvisor(t *testing.T, replies map[string]advisor.Advice) (*chat, *fakeAdvisor) {
	f := &fakeAdvisor{replies: replies}
	c := newChat(t)
	c.bot.cfg.Advisor = f
	return c, f
}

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

func (c *chat) waitForAdvice() *sentMessage {
	c.t.Helper()
	select {
	case result := <-c.bot.advice:
		c.bot.handleAdvice(c.t.Context(), result)
	case <-time.After(5 * time.Second):
		c.t.Fatal("no advice was requested")
	}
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
	if p.WarmDays != 7 || p.CoolDays != 14 || p.Pruning.EveryDays != 180 || p.Pruning.Next != plant.NewDate(2027, time.June, 28) {
		t.Errorf("saved %+v with pruning %+v", p, p.Pruning)
	}
	history, err := c.care.History(t.Context(), p.ID)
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
	c.says(bruno, "/hoje").expect(t, "Costela-de-adão")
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

func TestSuggestionUsedAsIs(t *testing.T) {
	c, _ := newChatWithAdvisor(t, map[string]advisor.Advice{"Antúrio": recognized("Anthurium andraeanum", true)})
	c.says(bruno, "/nova antúrio").expect(t, "Procurando os cuidados...")
	c.says(ana, "/hoje").expect(t, "Lavanda") // the bot keeps answering meanwhile
	c.waitForAdvice()

	c.lastID = 1 // the suggestion replaced the first message
	c.last().expect(t, "<b>Antúrio</b> (<i>Anthurium andraeanum</i>)", "a cada 3 dias no calor", toxicWarning, "Sugestão de IA")
	c.taps(bruno, "Usar")
	c.taps(bruno, "Hoje").expect(t, toxicWarning)
	c.taps(bruno, "Salvar")

	p := c.find("antúrio")
	if p.ScientificName != "Anthurium andraeanum" || p.WarmDays != 3 || p.Pruning.EveryDays != 45 || p.Warning != toxicWarning {
		t.Errorf("saved %+v", p)
	}
}

func TestSuggestionAdjusted(t *testing.T) {
	c, _ := newChatWithAdvisor(t, map[string]advisor.Advice{"Samambaia": recognized("Nephrolepis exaltata", false)})
	c.says(bruno, "/nova samambaia")
	c.waitForAdvice().expect(t, notSureNote)
	c.taps(bruno, "Ajustar")
	c.taps(bruno, "Manter a sugestão (3 e 6 dias)")
	c.data(c.lastID, "Manter a sugestão (45 dias)")
	c.taps(bruno, "90 dias")
	c.taps(bruno, "Hoje")
	c.taps(bruno, "Salvar")

	p := c.find("samambaia")
	if p.WarmDays != 3 || p.Pruning.EveryDays != 90 || p.Tips.Water == "" || p.Warning != "" {
		t.Errorf("saved %+v", p)
	}
}

func TestAmbiguousSpecies(t *testing.T) {
	ambiguous := advisor.Advice{Status: advisor.Ambiguous, Options: []advisor.Species{
		{CommonName: "Jasmim-manga", ScientificName: "Plumeria rubra"},
		{CommonName: "Jasmim-dos-poetas", ScientificName: "Jasminum polyanthum"},
	}}
	replies := map[string]advisor.Advice{
		"Jasmim": ambiguous, "Plumeria rubra": recognized("Plumeria rubra", true), "Jasminum polyanthum": ambiguous,
	}

	c, asked := newChatWithAdvisor(t, replies)
	c.says(bruno, "/nova jasmim")
	c.waitForAdvice().expect(t, "Qual é a sua?")
	c.taps(bruno, "Jasmim-manga (Plumeria rubra)").expect(t, "Procurando")
	c.waitForAdvice().expect(t, "<b>Jasmim</b> (<i>Plumeria rubra</i>)")
	if !slices.Equal(asked.asked, []string{"Jasmim", "Plumeria rubra"}) {
		t.Errorf("asked for %v", asked.asked)
	}

	c.says(bruno, "/nova jasmim")
	c.waitForAdvice()
	c.taps(bruno, "Nenhuma destas").expect(t, "Como ela gosta da rega?")

	c.says(bruno, "/nova jasmim")
	c.waitForAdvice()
	c.taps(bruno, "Jasmim-dos-poetas (Jasminum polyanthum)")
	c.waitForAdvice().expect(t, "Não reconheci essa planta.") // still ambiguous: stop asking
}

func TestNoSuggestionFallsBackToManual(t *testing.T) {
	c, _ := newChatWithAdvisor(t, map[string]advisor.Advice{"Xablau": {Status: advisor.Unknown}})
	c.says(bruno, "/nova xablau")
	c.waitForAdvice().expect(t, "Não reconheci essa planta.", "Como ela gosta da rega?")
	c.says(bruno, "/nova samambaia") // the fake advisor fails for this one
	c.waitForAdvice().expect(t, "Não consegui uma sugestão agora.", "Como ela gosta da rega?")
	if got := labels(c.last().keyboard); strings.HasPrefix(got[0], "Manter") {
		t.Errorf("offered to keep a suggestion that never came: %v", got)
	}
}

func TestAdviceForACanceledDraftIsDropped(t *testing.T) {
	c, _ := newChatWithAdvisor(t, map[string]advisor.Advice{"Samambaia": recognized("Nephrolepis exaltata", false)})
	c.says(bruno, "/nova samambaia")
	c.says(bruno, "/cancelar")
	c.waitForAdvice()
	c.messages[1].expect(t, "Procurando")
	if c.messages[1].edits != 0 {
		t.Error("the late advice changed the message")
	}
}
