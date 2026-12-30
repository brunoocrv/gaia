package care

import (
	"context"
	"errors"

	"gaia/internal/plant"
)

// Task is something to do for a plant, or the care that settled it.
type Task struct {
	Plant    plant.Plant
	Kind     plant.Kind
	DaysLate int
	Done     *plant.Care
}

// TaskRef identifies a task shown earlier. CareID is set when the task was
// shown as done; otherwise PlantSlug and Kind are.
type TaskRef struct {
	PlantSlug string
	Kind      plant.Kind
	CareID    int64
}

// Status is a plant with its upcoming dates.
type Status struct {
	Plant     plant.Plant
	NextCheck plant.Date // today for a plant that was never checked
}

// Statuses returns the plants in the routine, in display order.
func (s *Service) Statuses(ctx context.Context) ([]Status, error) {
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return nil, err
	}
	latest, err := s.store.LatestSoilChecks(ctx)
	if err != nil {
		return nil, err
	}
	var statuses []Status
	for _, p := range plants {
		if p.Archived {
			continue
		}
		next := s.Today()
		if last, ok := latest[p.Slug]; ok {
			next = p.NextCheck(last)
		}
		statuses = append(statuses, Status{Plant: p, NextCheck: next})
	}
	return statuses, nil
}

// Pending returns what is due today or late: soil checks first, then prunings.
func (s *Service) Pending(ctx context.Context) ([]Task, error) {
	statuses, err := s.Statuses(ctx)
	if err != nil {
		return nil, err
	}
	today := s.Today()
	var checks, prunings []Task
	for _, st := range statuses {
		if st.NextCheck <= today {
			checks = append(checks, st.task(plant.SoilCheck, today))
		}
		if st.Plant.Pruning != nil && st.Plant.Pruning.Next <= today {
			prunings = append(prunings, st.task(plant.PruningTask, today))
		}
	}
	return append(checks, prunings...), nil
}

func (st Status) task(kind plant.Kind, today plant.Date) Task {
	due := st.NextCheck
	if kind == plant.PruningTask {
		due = today
		if st.Plant.Pruning != nil {
			due = st.Plant.Pruning.Next
		}
	}
	return Task{Plant: st.Plant, Kind: kind, DaysLate: max(0, int(today-due))}
}

// Resolve returns the current state of tasks shown earlier. A task is done when
// the care it was shown with still stands, or when someone settled it today.
// Tasks of archived plants are left out.
func (s *Service) Resolve(ctx context.Context, refs []TaskRef) ([]Task, error) {
	statuses, err := s.Statuses(ctx)
	if err != nil {
		return nil, err
	}
	today := s.Today()
	todays, err := s.store.CaresOn(ctx, today)
	if err != nil {
		return nil, err
	}
	byPlant := make(map[string]Status, len(statuses))
	for _, st := range statuses {
		byPlant[st.Plant.Slug] = st
	}

	var tasks []Task
	for _, ref := range refs {
		var done *plant.Care
		if ref.CareID != 0 {
			c, err := s.store.Care(ctx, ref.CareID)
			if errors.Is(err, ErrCareNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			ref.PlantSlug, ref.Kind = c.PlantSlug, c.Action.Kind()
			if !c.Undone {
				done = &c
			}
		}
		st, ok := byPlant[ref.PlantSlug]
		if !ok {
			continue
		}
		if done == nil {
			done = lastOfKind(todays, ref.PlantSlug, ref.Kind)
		}
		task := st.task(ref.Kind, today)
		task.Done = done
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func lastOfKind(cares []plant.Care, plantSlug string, kind plant.Kind) *plant.Care {
	for i := len(cares) - 1; i >= 0; i-- {
		if cares[i].PlantSlug == plantSlug && cares[i].Action.Kind() == kind {
			return &cares[i]
		}
	}
	return nil
}
