package telegram

import (
	"strings"
	"testing"

	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

func TestCareCommands(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/regar jib ontem").expect(t, "<b>Jiboia</b>: regada por Bruno em 29/12")
	c.says(ana, "/regar jiboia ontem").expect(t, "Já estava registrado.", "regada por Bruno")
	c.says(ana, "/umida espada de sao jorge").expect(t, "ainda úmida, conferida por Ana")
	c.says(ana, "/podar alecrim 28/12/2026").expect(t, "podada por Ana em 28/12")
	c.taps(bruno, "Desfazer: Alecrim")
	c.says(bruno, "/historico alecrim").expect(t, "28/12  <b>Alecrim</b>: rega (carga inicial)")
	if strings.Contains(c.last().text, "poda") {
		t.Errorf("an undone care is still in the history: %s", c.last().text)
	}
}

func TestCareCommandMistakes(t *testing.T) {
	c := newChat(t)
	for text, want := range map[string]string{
		"/regar":                    "Use assim: /regar lavanda ontem",
		"/regar cacto":              "Não encontrei essa planta",
		"/regar lavanda 31/02":      "Não entendi a data",
		"/regar lavanda 31/12/2026": "Essa data ainda não chegou.",
		"/regar 28/12":              "Não encontrei essa planta",
		"/molhar lavanda":           "Não conheço esse comando",
	} {
		c.says(bruno, text).expect(t, want)
	}
}

func TestAmbiguousNameListsTheOptions(t *testing.T) {
	c := newChat(t)
	if _, err := c.care.AddPlant(t.Context(), care.NewPlant{Name: "Lavanda <roxa>", WarmDays: 5, CoolDays: 9}, plant.User{}); err != nil {
		t.Fatal(err)
	}
	c.says(bruno, "/regar lav").expect(t, "Lavanda, Lavanda &lt;roxa&gt;")
}

func TestIntervalCommand(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/intervalo espada de são jorge 10 25").expect(t, "a cada 10 dias no calor e a cada 25 dias no frio")
	c.says(bruno, "/intervalo lavanda 0 10").expect(t, "de 1 a 90 dias")
	c.says(bruno, "/intervalo lavanda 5").expect(t, "Use assim")
	c.says(bruno, "/intervalo lavanda cinco dez").expect(t, "Use assim")
	c.says(bruno, "/plantas").expect(t, "<b>Espada-de-são-jorge</b>\nConferir a terra: 07/01/2027\nPoda: 27/03/2027")
}

func TestTipCommand(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/dica lavanda").expect(t, "Rega: Regar só com a terra seca, na base", "Poda: Depois da florada")
	c.says(bruno, "/dica lavanda luz Sol pleno, 6 h ou mais").expect(t, "Luz: Sol pleno, 6 h ou mais", "Rega: Regar só")
	c.says(bruno, "/dica espada de são jorge rega Quase nunca").expect(t, "Rega: Quase nunca")
	c.says(bruno, "/dica lavanda luz "+strings.Repeat("a", 201)).expect(t, "até 200 caracteres")
}

func TestArchiveAndRestore(t *testing.T) {
	c := newChat(t)
	c.says(bruno, "/arquivar gard").expect(t, "Tirar <b>Gardênia</b> da rotina?")
	c.taps(bruno, "Manter").expect(t, "continua na rotina")
	c.says(bruno, "/arquivar gard")
	c.taps(bruno, "Arquivar").expect(t, "saiu da rotina")
	if strings.Contains(c.says(bruno, "/hoje").text, "Gardênia") {
		t.Error("an archived plant is still in /hoje")
	}
	c.says(bruno, "/restaurar").expect(t, "Arquivadas: Gardênia.")
	c.says(bruno, "/restaurar lavanda").expect(t, "Não encontrei essa planta entre as arquivadas")
	c.says(bruno, "/restaurar gardenia").expect(t, "voltou à rotina")
	c.says(bruno, "/hoje").expect(t, "Gardênia")
}
