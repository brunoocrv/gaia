// Package config reads the settings from environment variables.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"plant-bot/internal/reminder"
)

type Config struct {
	TelegramToken   string
	ChatID          int64   // 0 until configured
	AllowedUserIDs  []int64 // empty until configured
	ReminderTime    reminder.TimeOfDay
	DBPath          string
	AnthropicAPIKey string // empty disables suggestions
	AnthropicModel  string
}

// Load reads every setting through getenv and reports all problems at once.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		TelegramToken:   getenv("TELEGRAM_TOKEN"),
		DBPath:          cmp.Or(getenv("DB_PATH"), "./plants.db"),
		AnthropicAPIKey: getenv("ANTHROPIC_API_KEY"),
		AnthropicModel:  cmp.Or(getenv("ANTHROPIC_MODEL"), "claude-haiku-5-5"),
	}
	var chatErr, usersErr, timeErr, tokenErr error
	if cfg.TelegramToken == "" {
		tokenErr = errors.New("TELEGRAM_TOKEN is required")
	}
	if s := getenv("TELEGRAM_CHAT_ID"); s != "" {
		if cfg.ChatID, chatErr = strconv.ParseInt(s, 10, 64); chatErr != nil {
			chatErr = fmt.Errorf("TELEGRAM_CHAT_ID: %w", chatErr)
		}
	}
	if cfg.AllowedUserIDs, usersErr = parseIDs(getenv("ALLOWED_USER_IDS")); usersErr != nil {
		usersErr = fmt.Errorf("ALLOWED_USER_IDS: %w", usersErr)
	}
	if cfg.ReminderTime, timeErr = parseReminderTime(cmp.Or(getenv("REMINDER_TIME"), "08:00")); timeErr != nil {
		timeErr = fmt.Errorf("REMINDER_TIME: %w", timeErr)
	}
	return cfg, errors.Join(tokenErr, chatErr, usersErr, timeErr)
}

func parseIDs(list string) ([]int64, error) {
	var ids []int64
	for field := range strings.SplitSeq(list, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		id, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func parseReminderTime(s string) (reminder.TimeOfDay, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return reminder.TimeOfDay{}, fmt.Errorf("want HH:MM, got %q", s)
	}
	if t.Hour() >= reminder.LastHour {
		return reminder.TimeOfDay{}, fmt.Errorf("must be before %d:00", reminder.LastHour)
	}
	return reminder.TimeOfDay{Hour: t.Hour(), Minute: t.Minute()}, nil
}
