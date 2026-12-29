// Command bot runs the plant care bot.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // the container image has no time zone database

	"github.com/mymmrac/telego"

	"plant-bot/internal/advisor"
	"plant-bot/internal/care"
	"plant-bot/internal/config"
	"plant-bot/internal/reminder"
	"plant-bot/internal/storage"
	"plant-bot/internal/telegram"
	"plant-bot/seed"
)

const timeZone = "America/Sao_Paulo"

func main() {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	logger := slog.New(slog.NewTextHandler(redactor{
		w:       os.Stderr,
		secrets: []string{cfg.TelegramToken, cfg.AnthropicAPIKey},
	}, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg, logger); err != nil {
		logger.Error("bot stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	loc, err := time.LoadLocation(timeZone)
	if err != nil {
		return err
	}
	store, err := storage.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Seed(ctx, seed.Plants, time.Now()); err != nil {
		return err
	}

	client, err := telegram.NewClient(cfg.TelegramToken, logger)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return fmt.Errorf("identify bot: %w", err)
	}
	service := care.NewService(store, loc, time.Now)
	botConfig := telegram.Config{
		Username: me.Username,
		ChatID:   cfg.ChatID,
		UserIDs:  cfg.AllowedUserIDs,
		Now:      time.Now,
	}
	if cfg.AnthropicAPIKey != "" {
		botConfig.Advisor = advisor.New(cfg.AnthropicAPIKey, cfg.AnthropicModel, logger)
	}
	bot := telegram.New(client, service, botConfig, logger)
	if err := client.SetMyCommands(ctx, &telego.SetMyCommandsParams{Commands: bot.MenuCommands()}); err != nil {
		logger.Warn("command menu not updated", "err", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	updates, err := telegram.Poll(ctx, client)
	if err != nil {
		return fmt.Errorf("poll updates: %w", err)
	}

	var wg sync.WaitGroup
	if cfg.ChatID == 0 || len(cfg.AllowedUserIDs) == 0 {
		logger.Warn("setup mode: only /id works until TELEGRAM_CHAT_ID and ALLOWED_USER_IDS are set")
	} else {
		scheduler := &reminder.Scheduler{
			Routine:  service,
			Notifier: bot,
			Log:      store,
			Time:     cfg.ReminderTime,
			Location: loc,
			Now:      time.Now,
			Logger:   logger,
		}
		wg.Go(func() { scheduler.Run(ctx) })
	}
	logger.Info("bot started", "username", me.Username)
	bot.Run(ctx, updates)
	cancel()
	wg.Wait()
	logger.Info("bot stopped")
	return nil
}
