package config

import (
	"slices"
	"strings"
	"testing"

	"plant-bot/internal/reminder"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TELEGRAM_TOKEN": "t"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReminderTime != (reminder.TimeOfDay{Hour: 8}) || cfg.DBPath != "./plants.db" || cfg.AnthropicModel != "claude-haiku-5-5" {
		t.Errorf("defaults = %+v", cfg)
	}
	if cfg.ChatID != 0 || len(cfg.AllowedUserIDs) != 0 {
		t.Errorf("access should start empty: %+v", cfg)
	}
}

func TestLoad(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"TELEGRAM_TOKEN": "t", "TELEGRAM_CHAT_ID": "-1001234567890", "ALLOWED_USER_IDS": "111, 222,", "REMINDER_TIME": "07:30",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ChatID != -1001234567890 || !slices.Equal(cfg.AllowedUserIDs, []int64{111, 222}) {
		t.Errorf("access = %d, %v", cfg.ChatID, cfg.AllowedUserIDs)
	}
	if cfg.ReminderTime != (reminder.TimeOfDay{Hour: 7, Minute: 30}) {
		t.Errorf("reminder time = %+v", cfg.ReminderTime)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(env(map[string]string{"TELEGRAM_CHAT_ID": "group", "ALLOWED_USER_IDS": "1,bruno", "REMINDER_TIME": "21:00"}))
	if err == nil {
		t.Fatal("accepted invalid settings")
	}
	for _, name := range []string{"TELEGRAM_TOKEN", "TELEGRAM_CHAT_ID", "ALLOWED_USER_IDS", "REMINDER_TIME"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}
