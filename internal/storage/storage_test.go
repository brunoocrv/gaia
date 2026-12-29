package storage_test

import (
	"path/filepath"
	"testing"
	"time"

	"plant-bot/internal/plant"
	"plant-bot/internal/storage"
	"plant-bot/seed"
)

var now = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func open(t *testing.T, path string) *storage.Store {
	t.Helper()
	store, err := storage.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestSeedRunsOnlyOnAnEmptyDatabase(t *testing.T) {
	ctx := t.Context()
	// The space and percent sign check that the path is escaped in the DSN.
	path := filepath.Join(t.TempDir(), "my plants 100%.db")

	store := open(t, path)
	if err := store.Seed(ctx, seed.Plants, now); err != nil {
		t.Fatal(err)
	}
	if err := store.SetIntervals(ctx, "lavanda", 5, 10); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store = open(t, path)
	if err := store.Seed(ctx, seed.Plants, now); err != nil {
		t.Fatal(err)
	}
	plants, err := store.Plants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(plants) != 6 {
		t.Fatalf("got %d plants, want 6", len(plants))
	}
	lavender := plants[1]
	if lavender.ID != "lavanda" || lavender.WarmDays != 5 {
		t.Errorf("the second seed overwrote the plant: %+v", lavender)
	}
	if want := plant.NewDate(2027, time.March, 1); lavender.Pruning == nil || lavender.Pruning.Next != want {
		t.Errorf("pruning = %+v, want next on %s", lavender.Pruning, want)
	}
	history, err := store.History(ctx, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 6 || history[0].By.Name != "carga inicial" {
		t.Errorf("seeded history = %+v", history)
	}
}

func TestRemindersSurviveReopening(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "plants.db")
	today := plant.NewDate(2026, time.December, 29)

	store := open(t, path)
	if err := store.MarkReminderSent(ctx, today, now); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store = open(t, path)
	for date, want := range map[plant.Date]bool{today: true, today.AddDays(1): false} {
		if got, err := store.ReminderSent(ctx, date); err != nil || got != want {
			t.Errorf("ReminderSent(%s) = %t, %v; want %t", date, got, err, want)
		}
	}
}
