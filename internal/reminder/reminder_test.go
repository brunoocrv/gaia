package reminder

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"plant-bot/internal/care"
	"plant-bot/internal/plant"
)

var saoPaulo = time.FixedZone("BRT", -3*60*60)

// world fakes everything around the scheduler. Tests run in a synctest bubble,
// where the clock starts at 21:00 on 1999-12-31 in São Paulo.
type world struct {
	mu      sync.Mutex
	pending bool
	failure error
	sentAt  []string
	tries   int
	log     map[plant.Date]bool
}

func (w *world) Pending(context.Context) ([]care.Task, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.pending {
		return nil, nil
	}
	return []care.Task{{}}, nil
}

func (w *world) SendReminder(context.Context, []care.Task) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tries++
	if w.failure != nil {
		return w.failure
	}
	w.sentAt = append(w.sentAt, time.Now().In(saoPaulo).Format("02 15:04"))
	return nil
}

func (w *world) ReminderSent(_ context.Context, date plant.Date) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.log[date], nil
}

func (w *world) MarkReminderSent(_ context.Context, date plant.Date, _ time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.log[date] = true
	return nil
}

// set changes the world while the scheduler runs.
func (w *world) set(change func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	change()
}

func sleepUntil(day, hour, minute int) {
	time.Sleep(time.Until(time.Date(2000, time.January, day, hour, minute, 0, 0, saoPaulo)))
	synctest.Wait()
}

func (w *world) start(t *testing.T) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	s := &Scheduler{
		Routine: w, Notifier: w, Log: w,
		Time: TimeOfDay{Hour: 8}, Location: saoPaulo, Now: time.Now,
		Logger: slog.New(slog.DiscardHandler),
	}
	go s.Run(ctx)
	synctest.Wait()
	return func() { cancel(); synctest.Wait() }
}

func run(t *testing.T, name string, test func(t *testing.T, w *world)) {
	t.Run(name, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			test(t, &world{pending: true, log: map[plant.Date]bool{}})
		})
	})
}

func (w *world) expect(t *testing.T, want ...string) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.sentAt, want) {
		t.Errorf("sent at %v, want %v", w.sentAt, want)
	}
}

type rateLimited struct{ wait time.Duration }

func (rateLimited) Error() string               { return "too many requests" }
func (r rateLimited) RetryAfter() time.Duration { return r.wait }

func TestScheduler(t *testing.T) {
	run(t, "once a day at the set time", func(t *testing.T, w *world) {
		defer w.start(t)()
		sleepUntil(3, 12, 0)
		w.expect(t, "01 08:00", "02 08:00", "03 08:00")
	})

	run(t, "nothing on days with nothing due", func(t *testing.T, w *world) {
		w.pending = false
		defer w.start(t)()
		sleepUntil(1, 12, 0)
		w.set(func() { w.pending = true })
		sleepUntil(2, 12, 0)
		w.expect(t, "02 08:00")
	})

	run(t, "late start sends at once, restart does not repeat", func(t *testing.T, w *world) {
		sleepUntil(1, 10, 15)
		w.start(t)()
		w.expect(t, "01 10:15")
		sleepUntil(1, 11, 0)
		defer w.start(t)()
		sleepUntil(1, 20, 0)
		w.expect(t, "01 10:15")
	})

	run(t, "start in the evening waits for the next day", func(t *testing.T, w *world) {
		sleepUntil(1, 21, 0)
		defer w.start(t)()
		sleepUntil(2, 9, 0)
		w.expect(t, "02 08:00")
	})

	run(t, "retries with growing waits", func(t *testing.T, w *world) {
		w.failure = errors.New("network down")
		defer w.start(t)()
		sleepUntil(1, 8, 4) // attempts at 0s, 30s, 1m30s and 3m30s
		w.set(func() {
			if w.tries != 4 {
				t.Errorf("tried %d times in 4 minutes, want 4", w.tries)
			}
		})
		w.set(func() { w.failure = nil })
		sleepUntil(1, 9, 0)
		w.expect(t, "01 08:07")
	})

	run(t, "respects the requested wait", func(t *testing.T, w *world) {
		w.failure = rateLimited{wait: 5 * time.Minute}
		defer w.start(t)()
		sleepUntil(1, 8, 1)
		w.set(func() { w.failure = nil })
		sleepUntil(1, 9, 0)
		w.expect(t, "01 08:05")
	})
}
