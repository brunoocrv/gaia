// Package care implements what the household can do: see what is due, record
// care, undo it and manage plants.
package care

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"plant-bot/internal/plant"
)

const historyLimit = 10

var (
	ErrPlantNotFound     = errors.New("plant not found")
	ErrCareNotFound      = errors.New("care not found")
	ErrNewerPruning      = errors.New("a newer pruning action exists")
	ErrFutureDate        = errors.New("date is in the future")
	ErrNoPruningReminder = errors.New("plant has no pruning reminder")
	ErrInvalidInterval   = errors.New("interval out of range")
	ErrInvalidName       = errors.New("invalid plant name")
	ErrTipTooLong        = errors.New("tip too long")
)

// AmbiguousNameError reports a search that matched several plants.
type AmbiguousNameError struct {
	Names []string
}

func (e *AmbiguousNameError) Error() string {
	return "name matches several plants: " + strings.Join(e.Names, ", ")
}

// NameTakenError reports a name already used by another plant.
type NameTakenError struct {
	Existing plant.Plant
}

func (e *NameTakenError) Error() string {
	return "name already used by " + e.Existing.ID
}

type Store interface {
	Plants(ctx context.Context) ([]plant.Plant, error)
	AddPlant(ctx context.Context, p plant.Plant, lastWatered *plant.Care, at time.Time) error
	SetIntervals(ctx context.Context, plantID string, warmDays, coolDays int) error
	SetTips(ctx context.Context, plantID string, tips plant.Tips) error
	Archive(ctx context.Context, plantID string, at time.Time) error
	Restore(ctx context.Context, plantID string) error

	Record(ctx context.Context, c plant.Care, at time.Time) (recorded plant.Care, created bool, err error)
	Undo(ctx context.Context, id int64, at time.Time) (plant.Care, error)
	Care(ctx context.Context, id int64) (plant.Care, error)
	LatestSoilChecks(ctx context.Context) (map[string]plant.Care, error)
	CaresOn(ctx context.Context, date plant.Date) ([]plant.Care, error)
	History(ctx context.Context, plantID string, limit int) ([]plant.Care, error)
}

type Service struct {
	store Store
	loc   *time.Location
	now   func() time.Time
}

func NewService(store Store, loc *time.Location, now func() time.Time) *Service {
	return &Service{store: store, loc: loc, now: now}
}

func (s *Service) Today() plant.Date {
	return plant.DateOf(s.now().In(s.loc))
}

// Record registers an action. When the same action already exists for that plant
// and day, it returns the existing care and false.
func (s *Service) Record(ctx context.Context, plantID string, action plant.Action, date plant.Date, by plant.User) (plant.Care, bool, error) {
	if date > s.Today() {
		return plant.Care{}, false, ErrFutureDate
	}
	p, err := s.plantByID(ctx, plantID)
	if err != nil {
		return plant.Care{}, false, err
	}
	if p.Archived {
		return plant.Care{}, false, ErrPlantNotFound
	}
	if action == plant.PostponePruning && p.Pruning == nil {
		return plant.Care{}, false, ErrNoPruningReminder
	}
	return s.store.Record(ctx, plant.Care{PlantID: plantID, Action: action, Date: date, By: by}, s.now())
}

func (s *Service) Undo(ctx context.Context, careID int64) (plant.Care, error) {
	return s.store.Undo(ctx, careID, s.now())
}

// HistoryEntry is a care with the name of its plant.
type HistoryEntry struct {
	plant.Care
	PlantName string
}

// History returns the latest cares, newest first. An empty plantID means every plant.
func (s *Service) History(ctx context.Context, plantID string) ([]HistoryEntry, error) {
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return nil, err
	}
	cares, err := s.store.History(ctx, plantID, historyLimit)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(plants))
	for _, p := range plants {
		names[p.ID] = p.Name
	}
	entries := make([]HistoryEntry, len(cares))
	for i, c := range cares {
		entries[i] = HistoryEntry{Care: c, PlantName: names[c.PlantID]}
	}
	return entries, nil
}

// Find looks up a plant in the routine by name or unique name prefix.
func (s *Service) Find(ctx context.Context, name string) (plant.Plant, error) {
	return s.find(ctx, name, false)
}

// FindArchived is Find for archived plants.
func (s *Service) FindArchived(ctx context.Context, name string) (plant.Plant, error) {
	return s.find(ctx, name, true)
}

func (s *Service) find(ctx context.Context, name string, archived bool) (plant.Plant, error) {
	key := plant.NameKey(name)
	if key == "" {
		return plant.Plant{}, ErrPlantNotFound
	}
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return plant.Plant{}, err
	}
	var matches []plant.Plant
	for _, p := range plants {
		if p.Archived != archived {
			continue
		}
		candidate := plant.NameKey(p.Name)
		if candidate == key {
			return p, nil
		}
		if strings.HasPrefix(candidate, key) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return plant.Plant{}, ErrPlantNotFound
	case 1:
		return matches[0], nil
	default:
		names := make([]string, len(matches))
		for i, p := range matches {
			names[i] = p.Name
		}
		return plant.Plant{}, &AmbiguousNameError{Names: names}
	}
}

func (s *Service) plantByID(ctx context.Context, id string) (plant.Plant, error) {
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return plant.Plant{}, err
	}
	i := slices.IndexFunc(plants, func(p plant.Plant) bool { return p.ID == id })
	if i < 0 {
		return plant.Plant{}, ErrPlantNotFound
	}
	return plants[i], nil
}

func (s *Service) SetIntervals(ctx context.Context, plantID string, warmDays, coolDays int) error {
	if !ValidInterval(warmDays) || !ValidInterval(coolDays) {
		return ErrInvalidInterval
	}
	return s.store.SetIntervals(ctx, plantID, warmDays, coolDays)
}

func ValidInterval(days int) bool { return days >= 1 && days <= plant.MaxIntervalDays }

func (s *Service) SetTips(ctx context.Context, plantID string, tips plant.Tips) error {
	for _, tip := range []string{tips.Water, tips.Pruning, tips.Light} {
		if utf8.RuneCountInString(tip) > plant.MaxTipLength {
			return ErrTipTooLong
		}
	}
	return s.store.SetTips(ctx, plantID, tips)
}

func (s *Service) Archived(ctx context.Context) ([]plant.Plant, error) {
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(plants, func(p plant.Plant) bool { return !p.Archived }), nil
}

// Archive takes a plant out of the routine and keeps its history.
func (s *Service) Archive(ctx context.Context, plantID string) (plant.Plant, error) {
	if err := s.store.Archive(ctx, plantID, s.now()); err != nil {
		return plant.Plant{}, err
	}
	return s.plantByID(ctx, plantID)
}

func (s *Service) Restore(ctx context.Context, plantID string) error {
	return s.store.Restore(ctx, plantID)
}

// CheckName reports whether a new plant may use name.
func (s *Service) CheckName(ctx context.Context, name string) error {
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return err
	}
	return checkName(plants, name)
}

func checkName(plants []plant.Plant, name string) error {
	key := plant.NameKey(name)
	if key == "" || utf8.RuneCountInString(name) > plant.MaxNameLength {
		return ErrInvalidName
	}
	for _, p := range plants {
		if plant.NameKey(p.Name) == key {
			return &NameTakenError{Existing: p}
		}
	}
	return nil
}

// NewPlant describes a plant to be added to the routine.
type NewPlant struct {
	Name           string
	ScientificName string
	WarmDays       int
	CoolDays       int
	PruningDays    int // 0 means no pruning reminder
	Tips           plant.Tips
	Warning        string
	LastWatered    *plant.Date // nil when unknown, which leaves the plant due today
}

// AddPlant stores n at the end of the list.
func (s *Service) AddPlant(ctx context.Context, n NewPlant, by plant.User) (plant.Plant, error) {
	plants, err := s.store.Plants(ctx)
	if err != nil {
		return plant.Plant{}, err
	}
	if err := checkName(plants, n.Name); err != nil {
		return plant.Plant{}, err
	}
	if !ValidInterval(n.WarmDays) || !ValidInterval(n.CoolDays) {
		return plant.Plant{}, ErrInvalidInterval
	}
	today := s.Today()
	p := plant.Plant{
		ID: plant.NewID(n.Name, func(id string) bool {
			return slices.ContainsFunc(plants, func(p plant.Plant) bool { return p.ID == id })
		}),
		Name:           n.Name,
		ScientificName: n.ScientificName,
		WarmDays:       n.WarmDays,
		CoolDays:       n.CoolDays,
		Tips:           n.Tips,
		Warning:        n.Warning,
	}
	if n.PruningDays > 0 {
		p.Pruning = &plant.Pruning{EveryDays: n.PruningDays, Next: today.AddDays(n.PruningDays)}
	}
	var watering *plant.Care
	if n.LastWatered != nil {
		if *n.LastWatered > today {
			return plant.Plant{}, ErrFutureDate
		}
		watering = &plant.Care{PlantID: p.ID, Action: plant.Water, Date: *n.LastWatered, By: by}
	}
	if err := s.store.AddPlant(ctx, p, watering, s.now()); err != nil {
		return plant.Plant{}, fmt.Errorf("%s: %w", p.ID, err)
	}
	return p, nil
}
