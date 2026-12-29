// Command evaluate checks the quality of care suggestions against the real
// Claude API. It costs a few cents at most and is not part of the tests.
package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"text/tabwriter"

	"plant-bot/internal/advisor"
)

const parallelRequests = 4

func main() {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		fmt.Fprintln(os.Stderr, "ANTHROPIC_API_KEY is required")
		os.Exit(2)
	}
	model := cmp.Or(os.Getenv("ANTHROPIC_MODEL"), "claude-haiku-5-5")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	results := evaluate(ctx, advisor.New(key, model, logger), cases)
	if failed := report(os.Stdout, results); failed > 0 {
		fmt.Printf("\n%s: %d of %d failed\n", model, failed, len(results))
		os.Exit(1)
	}
	fmt.Printf("\n%s: all %d passed\n", model, len(results))
}

type suggester interface {
	Suggest(ctx context.Context, name string) (advisor.Advice, error)
}

type result struct {
	testCase
	advice   advisor.Advice
	problems []string
}

func evaluate(ctx context.Context, s suggester, cases []testCase) []result {
	results := make([]result, len(cases))
	slots := make(chan struct{}, parallelRequests)
	var wg sync.WaitGroup
	for i, tc := range cases {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			advice, err := s.Suggest(ctx, tc.name)
			results[i] = result{testCase: tc, advice: advice, problems: tc.check(advice, err)}
		})
	}
	wg.Wait()
	return results
}

func report(w io.Writer, results []result) (failed int) {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "PLANT\tSTATUS\tWARM\tCOOL\tPRUNING\tTOXIC\tPROBLEMS")
	for _, r := range results {
		routine := r.advice.Routine
		verdict := "-"
		if len(r.problems) > 0 {
			failed++
			verdict = fmt.Sprint(r.problems)
		}
		fmt.Fprintf(table, "%s\t%s\t%d\t%d\t%d\t%t\t%s\n", r.name, r.advice.Status,
			routine.WarmDays, routine.CoolDays, routine.PruningDays, routine.Toxic, verdict)
	}
	table.Flush()
	return failed
}
