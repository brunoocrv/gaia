package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gaia/internal/care"
	"gaia/internal/plant"
)

// seedAuthor signs the initial watering records. /historico shows it.
const seedAuthor = "carga inicial"

const plantColumns = `slug, name, position, warm_days, cool_days,
	pruning_days, next_pruning, water_tip, pruning_tip, light_tip, archived_at IS NOT NULL`

// querier is satisfied by both *sql.DB and *sql.Tx.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanPlant(row scanner) (plant.Plant, error) {
	var (
		p           plant.Plant
		pruningDays sql.NullInt64
		nextPruning sql.NullString
	)
	err := row.Scan(&p.Slug, &p.Name, &p.Position, &p.WarmDays, &p.CoolDays,
		&pruningDays, &nextPruning, &p.Tips.Water, &p.Tips.Pruning, &p.Tips.Light, &p.Archived)
	if err != nil {
		return plant.Plant{}, err
	}
	next, err := parseNullDate(nextPruning)
	if err != nil {
		return plant.Plant{}, err
	}
	if next != nil {
		p.Pruning = &plant.Pruning{EveryDays: int(pruningDays.Int64), Next: *next}
	}
	return p, nil
}

// Plants returns every plant in display order, archived ones included.
func (s *Store) Plants(ctx context.Context) ([]plant.Plant, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+plantColumns+" FROM plants ORDER BY position, slug")
	if err != nil {
		return nil, fmt.Errorf("list plants: %w", err)
	}
	defer rows.Close()

	var plants []plant.Plant
	for rows.Next() {
		p, err := scanPlant(rows)
		if err != nil {
			return nil, fmt.Errorf("list plants: %w", err)
		}
		plants = append(plants, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list plants: %w", err)
	}
	return plants, nil
}

// AddPlant stores p after the existing plants, along with its last watering when known.
func (s *Store) AddPlant(ctx context.Context, p plant.Plant, lastWatered *plant.Care, at time.Time) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(position), 0) + 1 FROM plants").Scan(&p.Position)
		if err != nil {
			return err
		}
		if err := insertPlant(ctx, tx, p); err != nil {
			return err
		}
		if lastWatered == nil {
			return nil
		}
		_, err = insertCare(ctx, tx, *lastWatered, at)
		return err
	})
	if err != nil {
		return fmt.Errorf("add plant: %w", err)
	}
	return nil
}

func insertPlant(ctx context.Context, q querier, p plant.Plant) error {
	var (
		pruningDays sql.NullInt64
		nextPruning sql.NullString
	)
	if p.Pruning != nil {
		pruningDays = sql.NullInt64{Int64: int64(p.Pruning.EveryDays), Valid: true}
		nextPruning = nullDate(&p.Pruning.Next)
	}
	_, err := q.ExecContext(ctx, `INSERT INTO plants
		(slug, name, position, warm_days, cool_days, pruning_days, next_pruning,
		 water_tip, pruning_tip, light_tip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Slug, p.Name, p.Position, p.WarmDays, p.CoolDays, pruningDays, nextPruning,
		p.Tips.Water, p.Tips.Pruning, p.Tips.Light)
	return err
}

func (s *Store) SetIntervals(ctx context.Context, plantSlug string, warmDays, coolDays int) error {
	return s.updatePlant(ctx, "UPDATE plants SET warm_days = ?, cool_days = ? WHERE slug = ?",
		warmDays, coolDays, plantSlug)
}

func (s *Store) SetTips(ctx context.Context, plantSlug string, tips plant.Tips) error {
	return s.updatePlant(ctx, "UPDATE plants SET water_tip = ?, pruning_tip = ?, light_tip = ? WHERE slug = ?",
		tips.Water, tips.Pruning, tips.Light, plantSlug)
}

func (s *Store) Archive(ctx context.Context, plantSlug string, at time.Time) error {
	return s.updatePlant(ctx, "UPDATE plants SET archived_at = COALESCE(archived_at, ?) WHERE slug = ?",
		timestamp(at), plantSlug)
}

func (s *Store) Restore(ctx context.Context, plantSlug string) error {
	return s.updatePlant(ctx, "UPDATE plants SET archived_at = NULL WHERE slug = ?", plantSlug)
}

func (s *Store) updatePlant(ctx context.Context, query string, args ...any) error {
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("update plant: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update plant: %w", err)
	}
	if changed == 0 {
		return care.ErrPlantNotFound
	}
	return nil
}

type seedPlant struct {
	Slug        string     `json:"slug"`
	Name        string     `json:"name"`
	WarmDays    int        `json:"warm_days"`
	CoolDays    int        `json:"cool_days"`
	PruningDays int        `json:"pruning_days"`
	NextPruning plant.Date `json:"next_pruning"`
	LastWatered plant.Date `json:"last_watered"`
	WaterTip    string     `json:"water_tip"`
	PruningTip  string     `json:"pruning_tip"`
}

// Seed loads the JSON plant list into an empty database. It does nothing once
// any plant exists.
func (s *Store) Seed(ctx context.Context, data []byte, at time.Time) error {
	var seeds []seedPlant
	if err := json.Unmarshal(data, &seeds); err != nil {
		return fmt.Errorf("decode seed: %w", err)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM plants)").Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		for i, sp := range seeds {
			p := plant.Plant{
				Slug:     sp.Slug,
				Name:     sp.Name,
				Position: i + 1,
				WarmDays: sp.WarmDays,
				CoolDays: sp.CoolDays,
				Pruning:  &plant.Pruning{EveryDays: sp.PruningDays, Next: sp.NextPruning},
				Tips:     plant.Tips{Water: sp.WaterTip, Pruning: sp.PruningTip},
			}
			if err := insertPlant(ctx, tx, p); err != nil {
				return fmt.Errorf("%s: %w", sp.Slug, err)
			}
			watering := plant.Care{
				PlantSlug: sp.Slug,
				Action:    plant.Water,
				Date:      sp.LastWatered,
				By:        plant.User{Name: seedAuthor},
			}
			if _, err := insertCare(ctx, tx, watering, at); err != nil {
				return fmt.Errorf("%s: %w", sp.Slug, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed plants: %w", err)
	}
	return nil
}
