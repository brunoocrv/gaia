// Package reminder sends the daily message with what is due.
package reminder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

const (
	// LastHour is when a late reminder is dropped in favor of the next day's.
	LastHour = 21

	minBackoff = 30 * time.Second
	maxBackoff = 10 * time.Minute
)

type TimeOfDay struct {
	Hour, Minute int
}

type Routine interface {
	Pending(ctx context.Context) ([]care.Task, error)
}

// Notifier delivers the reminder. Its error may implement
// RetryAfter() time.Duration to ask for a minimum wait.
type Notifier interface {
	SendReminder(ctx context.Context, tasks []care.Task) error
}

// Log remembers the days whose reminder went out.
type Log interface {
	ReminderSent(ctx context.Context, date plant.Date) (bool, error)
	MarkReminderSent(ctx context.Context, date plant.Date, at time.Time) error
}

type Scheduler struct {
	Routine  Routine
	Notifier Notifier
	Log      Log
	Time     TimeOfDay
	Location *time.Location
	Now      func() time.Time
	Logger   *slog.Logger
}

// Run sends one reminder a day until ctx is canceled. Started late, it sends
// the day's reminder at once if it is still missing.
func (s *Scheduler) Run(ctx context.Context) {
	var settled plant.Date // the last day that needs nothing more
	backoff := minBackoff
	for {
		now := s.Now().In(s.Location)
		today := plant.DateOf(now)

		var wait time.Duration
		switch {
		case settled == today || now.Hour() >= LastHour:
			wait = s.fireTime(now, 1).Sub(now)
		case now.Before(s.fireTime(now, 0)):
			wait = s.fireTime(now, 0).Sub(now)
		default:
			err := s.remind(ctx, today)
			if err == nil {
				settled = today
				backoff = minBackoff
				continue
			}
			wait = max(backoff, retryAfter(err))
			backoff = min(2*backoff, maxBackoff)
			s.Logger.Error("reminder failed", "err", err, "retry_in", wait)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// fireTime returns the reminder time daysAhead days after now. It goes through
// time.Date so that it stays right across clock changes.
func (s *Scheduler) fireTime(now time.Time, daysAhead int) time.Time {
	year, month, day := now.Date()
	return time.Date(year, month, day+daysAhead, s.Time.Hour, s.Time.Minute, 0, 0, s.Location)
}

func (s *Scheduler) remind(ctx context.Context, today plant.Date) error {
	sent, err := s.Log.ReminderSent(ctx, today)
	if err != nil || sent {
		return err
	}
	tasks, err := s.Routine.Pending(ctx)
	if err != nil {
		return fmt.Errorf("list pending tasks: %w", err)
	}
	if len(tasks) == 0 {
		return nil
	}
	// Shutdown must not come between sending and recording, or the next start
	// would send again.
	ctx = context.WithoutCancel(ctx)
	if err := s.Notifier.SendReminder(ctx, tasks); err != nil {
		return fmt.Errorf("send reminder: %w", err)
	}
	// The message is out, so a failure here must not send it again.
	if err := s.Log.MarkReminderSent(ctx, today, s.Now()); err != nil {
		s.Logger.Error("reminder sent but not recorded", "err", err)
	}
	return nil
}

func retryAfter(err error) time.Duration {
	if limited, ok := errors.AsType[interface {
		error
		RetryAfter() time.Duration
	}](err); ok {
		return limited.RetryAfter()
	}
	return 0
}
