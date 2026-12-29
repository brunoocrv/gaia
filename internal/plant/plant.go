// Package plant holds the care rules. It does no I/O.
package plant

import "time"

const (
	// PostponeDays is how far a pruning reminder moves when postponed.
	PostponeDays = 7

	MaxIntervalDays = 90
	MaxNameLength   = 40
	MaxTipLength    = 200
)

type Plant struct {
	ID             string
	Name           string
	ScientificName string
	Position       int
	WarmDays       int // days between soil checks from October to March
	CoolDays       int // days between soil checks from April to September
	Pruning        *Pruning
	Tips           Tips
	Warning        string
	Archived       bool
}

// Pruning is a plant's pruning reminder. A plant without one has a nil Pruning.
type Pruning struct {
	EveryDays int
	Next      Date
}

type Tips struct {
	Water   string
	Pruning string
	Light   string
}

type User struct {
	ID   int64
	Name string
}

// Kind groups the actions that answer the same question about a plant.
type Kind int

const (
	SoilCheck Kind = iota
	PruningTask
)

type Action string

const (
	Water           Action = "water"
	StillMoist      Action = "moist"
	Prune           Action = "prune"
	PostponePruning Action = "postpone"
)

func (a Action) Kind() Kind {
	if a == Prune || a == PostponePruning {
		return PruningTask
	}
	return SoilCheck
}

// Care is one recorded action on a plant.
type Care struct {
	ID      int64
	PlantID string
	Action  Action
	Date    Date
	By      User
	// PreviousPruning is the pruning date this action replaced, if any.
	PreviousPruning *Date
	Undone          bool
}

// NextCheck returns when the soil should be checked again, given the most
// recent Water or StillMoist care.
func (p Plant) NextCheck(last Care) Date {
	interval := p.checkInterval(last.Date)
	if last.Action == StillMoist {
		// A third of the interval, rounded to the nearest day.
		interval = max(1, (interval+1)/3)
	}
	return last.Date.AddDays(interval)
}

func (p Plant) checkInterval(on Date) int {
	if month := on.Time().Month(); month >= time.April && month <= time.September {
		return p.CoolDays
	}
	return p.WarmDays
}

// NextAfter returns the pruning date that results from doing action on date.
func (pr Pruning) NextAfter(action Action, date Date) Date {
	if action == PostponePruning {
		return date.AddDays(PostponeDays)
	}
	return date.AddDays(pr.EveryDays)
}
