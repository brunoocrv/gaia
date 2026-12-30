package care_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gaia/internal/care"
	"gaia/internal/plant"
	"gaia/internal/storage"
	"gaia/seed"
)

var (
	saoPaulo = time.FixedZone("BRT", -3*60*60)
	bruno    = plant.User{ID: 1, Name: "Bruno"}
	ana      = plant.User{ID: 2, Name: "Ana"}
)

type fixture struct {
	*care.Service
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "plants.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f := &fixture{now: time.Date(2026, 12, 29, 8, 0, 0, 0, saoPaulo)}
	if err := store.Seed(t.Context(), seed.Plants, f.now); err != nil {
		t.Fatal(err)
	}
	f.Service = care.NewService(store, saoPaulo, func() time.Time { return f.now })
	return f
}

func (f *fixture) record(t *testing.T, plantSlug string, action plant.Action, date plant.Date) plant.Care {
	t.Helper()
	c, created, err := f.Record(t.Context(), plantSlug, action, date, bruno)
	if err != nil || !created {
		t.Fatalf("Record(%s, %s, %s) = %t, %v", plantSlug, action, date, created, err)
	}
	return c
}

func (f *fixture) status(t *testing.T, plantSlug string) care.Status {
	t.Helper()
	statuses, err := f.Statuses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range statuses {
		if st.Plant.Slug == plantSlug {
			return st
		}
	}
	t.Fatalf("no status for %s", plantSlug)
	return care.Status{}
}

func (f *fixture) pendingIDs(t *testing.T) []string {
	t.Helper()
	tasks, err := f.Pending(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, task := range tasks {
		ids = append(ids, task.Plant.Slug)
	}
	return ids
}

func day(year int, month time.Month, d int) plant.Date { return plant.NewDate(year, month, d) }

func TestPending(t *testing.T) {
	f := newFixture(t)
	if got := f.pendingIDs(t); !slices.Equal(got, []string{"gardenia"}) {
		t.Errorf("on the 29th: %v", got)
	}

	f.now = f.now.AddDate(0, 0, 2)
	tasks, err := f.Pending(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	late := map[string]int{}
	for _, task := range tasks {
		late[task.Plant.Slug] = task.DaysLate
	}
	want := map[string]int{"gardenia": 2, "alecrim": 1, "lavanda": 1, "rafia": 1}
	if len(late) != len(want) {
		t.Fatalf("on the 31st: %v, want %v", late, want)
	}
	for id, days := range want {
		if late[id] != days {
			t.Errorf("%s is %d days late, want %d", id, late[id], days)
		}
	}
}

func TestTodayFollowsTheHouseholdClock(t *testing.T) {
	f := newFixture(t)
	f.now = time.Date(2026, 12, 30, 2, 59, 0, 0, time.UTC) // 23:59 on the 29th in São Paulo
	if got, want := f.Today(), day(2026, 12, 29); got != want {
		t.Errorf("Today() = %s, want %s", got, want)
	}
	f.now = f.now.Add(time.Minute)
	if got, want := f.Today(), day(2026, 12, 30); got != want {
		t.Errorf("a minute later, Today() = %s, want %s", got, want)
	}
}

func TestWateringAfterMoistOnTheSameDayWins(t *testing.T) {
	f := newFixture(t)
	f.record(t, "jiboia", plant.StillMoist, f.Today())
	if got, want := f.status(t, "jiboia").NextCheck, day(2026, 12, 31); got != want {
		t.Errorf("after moist: %s, want %s", got, want)
	}
	f.record(t, "jiboia", plant.Water, f.Today())
	if got, want := f.status(t, "jiboia").NextCheck, day(2027, 1, 4); got != want {
		t.Errorf("after water: %s, want %s", got, want)
	}
}

func TestBackdatedCareDoesNotReplaceANewerOne(t *testing.T) {
	f := newFixture(t)
	f.record(t, "jiboia", plant.Water, day(2026, 12, 20))
	if got, want := f.status(t, "jiboia").NextCheck, day(2027, 1, 3); got != want {
		t.Errorf("next check = %s, want %s", got, want)
	}

	f.record(t, "alecrim", plant.Prune, day(2026, 12, 28))
	f.record(t, "alecrim", plant.Prune, day(2026, 11, 1))
	if got, want := f.status(t, "alecrim").Plant.Pruning.Next, day(2027, 2, 11); got != want {
		t.Errorf("next pruning = %s, want %s", got, want)
	}
}

func TestRecordRejectsFutureDates(t *testing.T) {
	f := newFixture(t)
	_, _, err := f.Record(t.Context(), "jiboia", plant.Water, f.Today().AddDays(1), bruno)
	if !errors.Is(err, care.ErrFutureDate) {
		t.Errorf("got %v, want ErrFutureDate", err)
	}
}

func TestSimultaneousTapsLeaveOneRecord(t *testing.T) {
	f := newFixture(t)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		created int
		ids     = map[int64]bool{}
	)
	for i := range 20 {
		by := []plant.User{bruno, ana}[i%2]
		wg.Go(func() {
			c, isNew, err := f.Record(context.WithoutCancel(t.Context()), "gardenia", plant.Water, day(2026, 12, 29), by)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			ids[c.ID] = true
			if isNew {
				created++
			}
		})
	}
	wg.Wait()
	if created != 1 || len(ids) != 1 {
		t.Errorf("created %d records with IDs %v, want one", created, ids)
	}
}

func TestUndoWatering(t *testing.T) {
	f := newFixture(t)
	c := f.record(t, "gardenia", plant.Water, f.Today())
	if got := f.pendingIDs(t); len(got) != 0 {
		t.Fatalf("still pending: %v", got)
	}
	for range 2 { // the second undo changes nothing
		if _, err := f.Undo(t.Context(), c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.pendingIDs(t); !slices.Equal(got, []string{"gardenia"}) {
		t.Errorf("pending after undo: %v", got)
	}
	f.record(t, "gardenia", plant.Water, f.Today()) // may be recorded again
}

func TestUndoPruningRestoresThePreviousDates(t *testing.T) {
	f := newFixture(t)
	next := func() plant.Date { return f.status(t, "alecrim").Plant.Pruning.Next }
	original := next()

	postponed := f.record(t, "alecrim", plant.PostponePruning, f.Today())
	if got, want := next(), day(2027, 1, 5); got != want {
		t.Errorf("postponed to %s, want %s", got, want)
	}
	pruned := f.record(t, "alecrim", plant.Prune, f.Today())
	if got, want := next(), day(2027, 2, 12); got != want {
		t.Errorf("pruned until %s, want %s", got, want)
	}

	if _, err := f.Undo(t.Context(), postponed.ID); !errors.Is(err, care.ErrNewerPruning) {
		t.Errorf("undoing out of order: got %v, want ErrNewerPruning", err)
	}
	if _, err := f.Undo(t.Context(), pruned.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := next(), day(2027, 1, 5); got != want {
		t.Errorf("after undoing the pruning: %s, want %s", got, want)
	}
	if _, err := f.Undo(t.Context(), postponed.ID); err != nil {
		t.Fatal(err)
	}
	if got := next(); got != original {
		t.Errorf("after undoing the postponement: %s, want %s", got, original)
	}
}

func TestPlantWithoutPruningReminder(t *testing.T) {
	f := newFixture(t)
	p, err := f.AddPlant(t.Context(), care.NewPlant{Name: "Zamioculca", WarmDays: 7, CoolDays: 14}, bruno)
	if err != nil {
		t.Fatal(err)
	}
	c := f.record(t, p.Slug, plant.Prune, f.Today())
	if got := f.status(t, p.Slug).Plant.Pruning; got != nil {
		t.Errorf("pruning created a reminder: %+v", got)
	}
	if _, err := f.Undo(t.Context(), c.ID); err != nil {
		t.Errorf("undo: %v", err)
	}
	_, _, err = f.Record(t.Context(), p.Slug, plant.PostponePruning, f.Today(), bruno)
	if !errors.Is(err, care.ErrNoPruningReminder) {
		t.Errorf("postpone: got %v, want ErrNoPruningReminder", err)
	}
}

func TestAddPlant(t *testing.T) {
	f := newFixture(t)
	yesterday := f.Today().AddDays(-1)
	p, err := f.AddPlant(t.Context(), care.NewPlant{
		Name: "Samambaia", WarmDays: 2, CoolDays: 4, PruningDays: 60, LastWatered: &yesterday,
	}, ana)
	if err != nil {
		t.Fatal(err)
	}
	st := f.status(t, p.Slug)
	if st.NextCheck != day(2026, 12, 30) || st.Plant.Pruning.Next != day(2027, 2, 27) {
		t.Errorf("next check %s, next pruning %s", st.NextCheck, st.Plant.Pruning.Next)
	}
	statuses, err := f.Statuses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if last := statuses[len(statuses)-1].Plant.Slug; last != p.Slug {
		t.Errorf("last plant is %s, want the new one", last)
	}

	if _, err := f.AddPlant(t.Context(), care.NewPlant{Name: "Costela-de-adão", WarmDays: 5, CoolDays: 9}, ana); err != nil {
		t.Fatal(err)
	}
	if got := f.pendingIDs(t); !slices.Contains(got, "costela-de-adao") {
		t.Errorf("a plant with no watering should be due today, got %v", got)
	}
}

func TestAddPlantRejectsBadInput(t *testing.T) {
	f := newFixture(t)
	add := func(name string, warm int) error {
		_, err := f.AddPlant(t.Context(), care.NewPlant{Name: name, WarmDays: warm, CoolDays: 9}, bruno)
		return err
	}
	if _, ok := errors.AsType[*care.NameTakenError](add("GARDENIA", 5)); !ok {
		t.Error("accepted a name that differs only in case and accents")
	}
	for _, name := range []string{"", "  ", strings.Repeat("a", 41)} {
		if err := add(name, 5); !errors.Is(err, care.ErrInvalidName) {
			t.Errorf("name %q: got %v", name, err)
		}
	}
	for _, days := range []int{0, 91} {
		if err := add("Samambaia", days); !errors.Is(err, care.ErrInvalidInterval) {
			t.Errorf("%d days: got %v", days, err)
		}
	}
}

func TestArchive(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if _, err := f.Archive(ctx, "gardenia"); err != nil {
		t.Fatal(err)
	}
	if got := f.pendingIDs(t); len(got) != 0 {
		t.Errorf("an archived plant is pending: %v", got)
	}
	if _, err := f.Find(ctx, "gardenia"); !errors.Is(err, care.ErrPlantNotFound) {
		t.Errorf("Find: got %v", err)
	}
	if _, _, err := f.Record(ctx, "gardenia", plant.Water, f.Today(), bruno); !errors.Is(err, care.ErrPlantNotFound) {
		t.Errorf("Record: got %v", err)
	}
	history, err := f.History(ctx, "gardenia")
	if err != nil || len(history) != 1 || history[0].PlantName != "Gardênia" {
		t.Errorf("history = %+v, %v", history, err)
	}
	if p, err := f.FindArchived(ctx, "gard"); err != nil || p.Slug != "gardenia" {
		t.Errorf("FindArchived = %q, %v", p.Slug, err)
	}
	if err := f.Restore(ctx, "gardenia"); err != nil {
		t.Fatal(err)
	}
	if got := f.pendingIDs(t); !slices.Equal(got, []string{"gardenia"}) {
		t.Errorf("pending after restoring: %v", got)
	}
}

func TestFind(t *testing.T) {
	f := newFixture(t)
	if _, err := f.AddPlant(t.Context(), care.NewPlant{Name: "Lavanda roxa", WarmDays: 5, CoolDays: 9}, bruno); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"gard": "gardenia", "RAFIA": "rafia", "espada de sao": "espada", "lavanda": "lavanda", "lavanda r": "lavanda-roxa",
	} {
		if p, err := f.Find(t.Context(), query); err != nil || p.Slug != want {
			t.Errorf("Find(%q) = %q, %v; want %q", query, p.Slug, err, want)
		}
	}
	_, err := f.Find(t.Context(), "lav")
	if ambiguous, ok := errors.AsType[*care.AmbiguousNameError](err); !ok || len(ambiguous.Names) != 2 {
		t.Errorf("Find(lav): got %v", err)
	}
	for _, query := range []string{"", "cacto"} {
		if _, err := f.Find(t.Context(), query); !errors.Is(err, care.ErrPlantNotFound) {
			t.Errorf("Find(%q): got %v", query, err)
		}
	}
}

func TestResolve(t *testing.T) {
	f := newFixture(t)
	watered := f.record(t, "gardenia", plant.Water, f.Today())
	refs := []care.TaskRef{
		{PlantSlug: "gardenia", Kind: plant.SoilCheck}, // a stale button: the plant was watered since
		{PlantSlug: "lavanda", Kind: plant.SoilCheck},
	}
	resolve := func(refs ...care.TaskRef) []care.Task {
		t.Helper()
		tasks, err := f.Resolve(t.Context(), refs)
		if err != nil {
			t.Fatal(err)
		}
		return tasks
	}

	tasks := resolve(refs...)
	if len(tasks) != 2 || tasks[0].Done == nil || tasks[0].Done.ID != watered.ID || tasks[1].Done != nil {
		t.Errorf("same day: %+v", tasks)
	}

	f.now = f.now.AddDate(0, 0, 1)
	if tasks := resolve(care.TaskRef{CareID: watered.ID}); tasks[0].Done == nil {
		t.Error("a care shown as done should stay done the next day")
	}
	if tasks := resolve(refs[0]); tasks[0].Done != nil {
		t.Error("yesterday's care should not settle an open button today")
	}
	if _, err := f.Undo(t.Context(), watered.ID); err != nil {
		t.Fatal(err)
	}
	if tasks := resolve(care.TaskRef{CareID: watered.ID}); tasks[0].Done != nil || tasks[0].Plant.Slug != "gardenia" {
		t.Errorf("after undo: %+v", tasks)
	}
}
