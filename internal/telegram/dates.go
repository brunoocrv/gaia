package telegram

import (
	"errors"
	"regexp"
	"strconv"
	"time"

	"plant-bot/internal/plant"
)

var errBadDate = errors.New("unrecognized date")

var datePattern = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})(?:/(\d{4}))?$`)

// parseDate reads the dates people type: hoje, ontem, 28/12 and 28/12/2026.
// Without a year it picks the latest occurrence that is not in the future.
func parseDate(text string, today plant.Date) (plant.Date, error) {
	switch plant.NameKey(text) {
	case "hoje":
		return today, nil
	case "ontem":
		return today.AddDays(-1), nil
	}
	match := datePattern.FindStringSubmatch(text)
	if match == nil {
		return 0, errBadDate
	}
	day, _ := strconv.Atoi(match[1]) // the pattern only lets digits through
	month, _ := strconv.Atoi(match[2])
	if match[3] != "" {
		year, _ := strconv.Atoi(match[3])
		return validDate(year, month, day)
	}
	thisYear := today.Time().Year()
	// February 29 can be up to eight years back.
	for year := thisYear; year >= thisYear-8; year-- {
		if date, err := validDate(year, month, day); err == nil && date <= today {
			return date, nil
		}
	}
	return 0, errBadDate
}

func validDate(year, month, day int) (plant.Date, error) {
	date := plant.NewDate(year, time.Month(month), day)
	if t := date.Time(); int(t.Month()) != month || t.Day() != day {
		return 0, errBadDate // time.Date rolled over something like 31/02
	}
	return date, nil
}

// formatDate shows the year only when it is not the current one.
func formatDate(d, today plant.Date) string {
	if d.Time().Year() == today.Time().Year() {
		return d.Time().Format("02/01")
	}
	return d.Time().Format("02/01/2006")
}
