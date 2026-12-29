package main

import (
	"errors"
	"testing"

	"plant-bot/internal/advisor"
)

func TestCheck(t *testing.T) {
	aloe := known("babosa", succulent, true)
	advise := func(warm, cool int, toxic bool) advisor.Advice {
		return advisor.Advice{Status: advisor.Recognized, Routine: advisor.Routine{WarmDays: warm, CoolDays: cool, Toxic: toxic}}
	}
	tests := []struct {
		name     string
		tc       testCase
		advice   advisor.Advice
		err      error
		problems int
	}{
		{"good", aloe, advise(15, 30, true), nil, 0},
		{"watered like a fern, no warning", aloe, advise(2, 4, false), nil, 3},
		{"failed request", aloe, advisor.Advice{}, errors.New("timeout"), 1},
		{"invented plant recognized", testCase{want: advisor.Unknown}, advise(5, 9, false), nil, 1},
		{"invented plant refused", testCase{want: advisor.Unknown}, advisor.Advice{Status: advisor.Unknown}, nil, 0},
	}
	for _, tt := range tests {
		if got := tt.tc.check(tt.advice, tt.err); len(got) != tt.problems {
			t.Errorf("%s: %v, want %d problems", tt.name, got, tt.problems)
		}
	}
}
