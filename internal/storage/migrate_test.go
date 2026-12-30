package storage_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"gaia/internal/plant"
)

func TestSlugMigrationKeepsPlantsAndHistory(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "plants.db")
	initial, err := os.ReadFile("migrations/001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, string(initial)+`
		INSERT INTO plants (id, name, position, warm_days, cool_days) VALUES
			('espada', 'Espada-de-são-jorge', 1, 15, 30),
			('costela-de-adao', 'Costela-de-adão', 2, 5, 9),
			('jiboia', 'Jiboia', 3, 6, 10);
		INSERT INTO cares (plant_id, action, date, created_at)
			VALUES ('espada', 'water', '2026-12-28', '2026-12-29T12:00:00Z');
		PRAGMA user_version = 1;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store := open(t, path)
	plants, err := store.Plants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{
		{"espada", "Espada de São Jorge"},
		{"costela-de-adao", "Costela de adão"},
		{"jiboia", "Jiboia"},
	}
	if len(plants) != len(want) {
		t.Fatalf("got %d plants, want %d", len(plants), len(want))
	}
	for i, p := range plants {
		if p.Slug != want[i][0] || p.Name != want[i][1] {
			t.Errorf("plant %d = %q, %q; want %q", i, p.Slug, p.Name, want[i])
		}
	}
	history, err := store.History(ctx, "espada", 10)
	if err != nil || len(history) != 1 || history[0].Action != plant.Water {
		t.Errorf("history = %+v, %v", history, err)
	}
}
