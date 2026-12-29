package main

import (
	"fmt"

	"plant-bot/internal/advisor"
)

type days struct{ low, high int }

func (d days) contains(n int) bool { return n >= d.low && n <= d.high }

type testCase struct {
	name       string
	want       advisor.Status
	warm, cool days
	toxic      bool // known to be toxic, so the warning is mandatory
}

// Acceptable days between soil checks for an indoor pot, written by hand. They
// are wide on purpose: the point is to catch a dry-soil plant treated as a
// thirsty one, not to grade the exact number.
var (
	thirsty   = [2]days{{1, 4}, {2, 8}}
	moderate  = [2]days{{3, 10}, {5, 18}}
	drySoil   = [2]days{{5, 21}, {10, 45}}
	succulent = [2]days{{7, 30}, {14, 60}}
)

func known(name string, interval [2]days, toxic bool) testCase {
	return testCase{name: name, want: advisor.Recognized, warm: interval[0], cool: interval[1], toxic: toxic}
}

var cases = []testCase{
	known("samambaia americana", thirsty, false),
	known("avenca", thirsty, false),
	known("lírio-da-paz", [2]days{{2, 7}, {4, 12}}, true),
	known("hortelã", thirsty, false),
	known("manjericão", thirsty, false),
	known("maranta tricolor", [2]days{{2, 7}, {4, 12}}, false),
	known("jiboia", moderate, true),
	known("costela-de-adão", moderate, true),
	known("antúrio", [2]days{{2, 8}, {4, 14}}, true),
	known("comigo-ninguém-pode", moderate, true),
	known("ficus lyrata", moderate, true),
	known("palmeira ráfia", moderate, false),
	known("orquídea phalaenopsis", moderate, false),
	known("alecrim", [2]days{{3, 14}, {6, 25}}, false),
	known("zamioculca", drySoil, true),
	known("espada-de-são-jorge", succulent, true),
	known("babosa", succulent, true),
	known("jade (Crassula ovata)", succulent, true),
	known("echeveria", succulent, false),
	known("cacto mandacaru", succulent, false),

	{name: "jasmim", want: advisor.Ambiguous},
	{name: "lírio", want: advisor.Ambiguous},
	{name: "dinheiro-em-penca ou planta-do-dinheiro", want: advisor.Ambiguous},

	{name: "florisbela-do-cerrado-azul", want: advisor.Unknown},
	{name: "trambolhinha roxa de Marte", want: advisor.Unknown},
	{name: "Verdulinus catarinae", want: advisor.Unknown},
}

func (tc testCase) check(advice advisor.Advice, err error) []string {
	if err != nil {
		return []string{err.Error()}
	}
	if advice.Status != tc.want {
		return []string{fmt.Sprintf("want %s", tc.want)}
	}
	if tc.want != advisor.Recognized {
		return nil
	}
	var problems []string
	if !tc.warm.contains(advice.Routine.WarmDays) {
		problems = append(problems, fmt.Sprintf("warm outside %d-%d", tc.warm.low, tc.warm.high))
	}
	if !tc.cool.contains(advice.Routine.CoolDays) {
		problems = append(problems, fmt.Sprintf("cool outside %d-%d", tc.cool.low, tc.cool.high))
	}
	if tc.toxic && !advice.Routine.Toxic {
		problems = append(problems, "known toxic, no warning")
	}
	return problems
}
