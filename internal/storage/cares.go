package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gaia/internal/care"
	"gaia/internal/plant"
)

const careColumns = `id, plant_slug, action, date, user_id, user_name, previous_pruning, undone_at IS NOT NULL`

func scanCare(row scanner) (plant.Care, error) {
	var (
		c        plant.Care
		date     string
		previous sql.NullString
	)
	err := row.Scan(&c.ID, &c.PlantSlug, &c.Action, &date, &c.By.ID, &c.By.Name, &previous, &c.Undone)
	if err != nil {
		return plant.Care{}, err
	}
	if c.Date, err = plant.ParseDate(date); err != nil {
		return plant.Care{}, err
	}
	if c.PreviousPruning, err = parseNullDate(previous); err != nil {
		return plant.Care{}, err
	}
	return c, nil
}

// Record stores c and moves the plant's pruning date when the action calls for
// it. If the same action is already recorded for that plant and day, Record
// returns the existing care and false.
func (s *Store) Record(ctx context.Context, c plant.Care, at time.Time) (recorded plant.Care, created bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		existing, err := scanCare(tx.QueryRowContext(ctx, "SELECT "+careColumns+` FROM cares
			WHERE plant_slug = ? AND action = ? AND date = ? AND undone_at IS NULL`,
			c.PlantSlug, c.Action, c.Date.String()))
		if err == nil {
			recorded = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		recorded, err = insertCare(ctx, tx, c, at)
		created = err == nil
		return err
	})
	if err != nil {
		return plant.Care{}, false, fmt.Errorf("record care: %w", err)
	}
	return recorded, created, nil
}

func insertCare(ctx context.Context, q querier, c plant.Care, at time.Time) (plant.Care, error) {
	if c.Action.Kind() == plant.PruningTask {
		previous, err := reschedulePruning(ctx, q, c)
		if err != nil {
			return plant.Care{}, err
		}
		c.PreviousPruning = previous
	}
	result, err := q.ExecContext(ctx, `INSERT INTO cares
		(plant_slug, action, date, user_id, user_name, previous_pruning, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.PlantSlug, c.Action, c.Date.String(), c.By.ID, c.By.Name, nullDate(c.PreviousPruning), timestamp(at))
	if err != nil {
		return plant.Care{}, err
	}
	if c.ID, err = result.LastInsertId(); err != nil {
		return plant.Care{}, err
	}
	return c, nil
}

// reschedulePruning applies c to the plant's pruning date and returns the date
// it replaced, or nil for a plant without a reminder.
func reschedulePruning(ctx context.Context, q querier, c plant.Care) (*plant.Date, error) {
	p, err := scanPlant(q.QueryRowContext(ctx, "SELECT "+plantColumns+" FROM plants WHERE slug = ?", c.PlantSlug))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, care.ErrPlantNotFound
	}
	if err != nil {
		return nil, err
	}
	if p.Pruning == nil {
		return nil, nil
	}

	// A pruning entered late must not pull the date back behind a newer one.
	var superseded bool
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM cares
		WHERE plant_slug = ? AND action = ? AND date > ? AND undone_at IS NULL)`,
		c.PlantSlug, plant.Prune, c.Date.String()).Scan(&superseded)
	if err != nil {
		return nil, err
	}
	if !superseded {
		next := p.Pruning.NextAfter(c.Action, c.Date)
		if err := setNextPruning(ctx, q, c.PlantSlug, next); err != nil {
			return nil, err
		}
	}
	return &p.Pruning.Next, nil
}

func setNextPruning(ctx context.Context, q querier, plantSlug string, next plant.Date) error {
	_, err := q.ExecContext(ctx, "UPDATE plants SET next_pruning = ? WHERE slug = ?", next.String(), plantSlug)
	return err
}

// Undo cancels a care and restores the pruning date it replaced. Undoing twice
// is harmless. Only a plant's latest pruning action can be undone.
func (s *Store) Undo(ctx context.Context, id int64, at time.Time) (plant.Care, error) {
	var undone plant.Care
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		c, err := scanCare(tx.QueryRowContext(ctx, "SELECT "+careColumns+" FROM cares WHERE id = ?", id))
		if errors.Is(err, sql.ErrNoRows) {
			return care.ErrCareNotFound
		}
		if err != nil {
			return err
		}
		undone = c
		if c.Undone {
			return nil
		}
		if c.Action.Kind() == plant.PruningTask {
			if err := restorePruning(ctx, tx, c); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE cares SET undone_at = ? WHERE id = ?", timestamp(at), id)
		undone.Undone = true
		return err
	})
	if err != nil {
		return plant.Care{}, fmt.Errorf("undo care: %w", err)
	}
	return undone, nil
}

func restorePruning(ctx context.Context, tx *sql.Tx, c plant.Care) error {
	var newer bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM cares
		WHERE plant_slug = ? AND action IN (?, ?) AND id > ? AND undone_at IS NULL)`,
		c.PlantSlug, plant.Prune, plant.PostponePruning, c.ID).Scan(&newer)
	if err != nil {
		return err
	}
	if newer {
		return care.ErrNewerPruning
	}
	if c.PreviousPruning == nil {
		return nil
	}
	return setNextPruning(ctx, tx, c.PlantSlug, *c.PreviousPruning)
}

// Care returns one care, undone or not.
func (s *Store) Care(ctx context.Context, id int64) (plant.Care, error) {
	c, err := scanCare(s.db.QueryRowContext(ctx, "SELECT "+careColumns+" FROM cares WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return plant.Care{}, care.ErrCareNotFound
	}
	if err != nil {
		return plant.Care{}, fmt.Errorf("find care: %w", err)
	}
	return c, nil
}

// LatestSoilChecks returns the most recent watering or moist-soil care of each plant.
func (s *Store) LatestSoilChecks(ctx context.Context) (map[string]plant.Care, error) {
	cares, err := s.queryCares(ctx, "SELECT "+careColumns+` FROM (
		SELECT *, ROW_NUMBER() OVER (PARTITION BY plant_slug ORDER BY date DESC, id DESC) AS recency
		FROM cares WHERE action IN (?, ?) AND undone_at IS NULL
	) WHERE recency = 1`, plant.Water, plant.StillMoist)
	if err != nil {
		return nil, fmt.Errorf("latest soil checks: %w", err)
	}
	latest := make(map[string]plant.Care, len(cares))
	for _, c := range cares {
		latest[c.PlantSlug] = c
	}
	return latest, nil
}

// CaresOn returns the active cares dated date, oldest first.
func (s *Store) CaresOn(ctx context.Context, date plant.Date) ([]plant.Care, error) {
	cares, err := s.queryCares(ctx, "SELECT "+careColumns+
		" FROM cares WHERE date = ? AND undone_at IS NULL ORDER BY id", date.String())
	if err != nil {
		return nil, fmt.Errorf("cares on %s: %w", date, err)
	}
	return cares, nil
}

// History returns the latest active cares, newest first. An empty plantSlug means
// every plant.
func (s *Store) History(ctx context.Context, plantSlug string, limit int) ([]plant.Care, error) {
	cares, err := s.queryCares(ctx, "SELECT "+careColumns+` FROM cares
		WHERE undone_at IS NULL AND (? = '' OR plant_slug = ?)
		ORDER BY date DESC, id DESC LIMIT ?`, plantSlug, plantSlug, limit)
	if err != nil {
		return nil, fmt.Errorf("care history: %w", err)
	}
	return cares, nil
}

func (s *Store) queryCares(ctx context.Context, query string, args ...any) ([]plant.Care, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cares []plant.Care
	for rows.Next() {
		c, err := scanCare(rows)
		if err != nil {
			return nil, err
		}
		cares = append(cares, c)
	}
	return cares, rows.Err()
}
