package plant

import (
	"testing"
	"time"
)

func date(t *testing.T, s string) Date {
	t.Helper()
	d, err := ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNextCheck(t *testing.T) {
	var (
		snakePlant = Plant{WarmDays: 15, CoolDays: 30}
		gardenia   = Plant{WarmDays: 1, CoolDays: 4}
		lavender   = Plant{WarmDays: 2, CoolDays: 10}
		pothos     = Plant{WarmDays: 6, CoolDays: 10}
	)
	tests := []struct {
		name   string
		plant  Plant
		action Action
		on     string
		want   string
	}{
		{"watered, long interval", snakePlant, Water, "2026-12-28", "2027-01-12"},
		{"watered, daily", gardenia, Water, "2026-12-28", "2026-12-29"},
		{"moist, short interval", lavender, StillMoist, "2026-12-30", "2026-12-31"},
		{"moist, long interval", snakePlant, StillMoist, "2027-01-12", "2027-01-17"},
		{"moist never rounds to zero", gardenia, StillMoist, "2026-12-28", "2026-12-29"},
		{"moist rounds down", pothos, StillMoist, "2027-04-01", "2027-04-04"},
		{"last warm days use the warm interval", pothos, Water, "2027-03-30", "2027-04-05"},
		{"first cool day uses the cool interval", pothos, Water, "2027-04-01", "2027-04-11"},
		{"last cool day", pothos, Water, "2027-09-30", "2027-10-10"},
		{"first warm day", pothos, Water, "2027-10-01", "2027-10-07"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.plant.NextCheck(Care{Action: tt.action, Date: date(t, tt.on)})
			if got != date(t, tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestNextPruning(t *testing.T) {
	rosemary := Pruning{EveryDays: 45}
	if got, want := rosemary.NextAfter(Prune, date(t, "2027-01-26")), date(t, "2027-03-12"); got != want {
		t.Errorf("pruned: got %s, want %s", got, want)
	}
	if got, want := rosemary.NextAfter(PostponePruning, date(t, "2027-01-26")), date(t, "2027-02-02"); got != want {
		t.Errorf("postponed: got %s, want %s", got, want)
	}
}

func TestDateOfUsesTheLocalDay(t *testing.T) {
	saoPaulo := time.FixedZone("BRT", -3*60*60)
	lateEvening := time.Date(2026, 12, 29, 23, 59, 0, 0, saoPaulo)
	if got, want := DateOf(lateEvening), date(t, "2026-12-29"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := DateOf(lateEvening.UTC()), date(t, "2026-12-30"); got != want {
		t.Errorf("in UTC: got %s, want %s", got, want)
	}
}

func TestNameKey(t *testing.T) {
	for _, name := range []string{"Espada-de-São-Jorge", "espada de sao jorge", "  ESPADA  de são-jorge "} {
		if got := NameKey(name); got != "espada de sao jorge" {
			t.Errorf("NameKey(%q) = %q", name, got)
		}
	}
}

func TestDisplayName(t *testing.T) {
	for typed, want := range map[string]string{
		"espada-de-são-jorge": "Espada de São Jorge",
		"costela_de_adão":     "Costela de Adão",
		"  jiboia   da SALA ": "Jiboia da SALA",
		"Flor De Maio":        "Flor de Maio",
		"érica":               "Érica",
		"---":                 "",
	} {
		if got := DisplayName(typed); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", typed, got, want)
		}
	}
}

func TestNewSlug(t *testing.T) {
	tests := []struct {
		name  string
		taken []string
		want  string
	}{
		{"Gardênia", nil, "gardenia"},
		{"Espada-de-são-jorge", nil, "espada-de-sao-jorge"},
		{"Jiboia (sala)", nil, "jiboia-sala"},
		{"Jiboia", []string{"jiboia", "jiboia-2"}, "jiboia-3"},
		{"🌵", nil, "plant"},
		{"Primeira samambaia da varanda grande", nil, "primeira-samambaia-da-varanda-gr"},
		{"Primeira samambaia da varanda grande", []string{"primeira-samambaia-da-varanda-gr"}, "primeira-samambaia-da-varanda-2"},
	}
	for _, tt := range tests {
		taken := func(id string) bool {
			for _, other := range tt.taken {
				if id == other {
					return true
				}
			}
			return false
		}
		got := NewSlug(tt.name, taken)
		if got != tt.want {
			t.Errorf("NewSlug(%q) = %q, want %q", tt.name, got, tt.want)
		}
		if len(got) > maxSlugLength {
			t.Errorf("NewSlug(%q) is %d bytes long", tt.name, len(got))
		}
	}
}
