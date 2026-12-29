package advisor

import (
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

func fern(changes map[string]any) map[string]any {
	r := map[string]any{
		"status": "recognized", "common_name": "Samambaia", "scientific_name": "Nephrolepis exaltata",
		"options": []any{}, "warm_days": 2, "cool_days": 4, "pruning_days": 60,
		"water_tip": "Regar quando a superfície secar.", "pruning_tip": "Tirar folhas secas.", "light_tip": "Claridade sem sol direto.",
		"toxicity": "not_sure",
	}
	maps.Copy(r, changes)
	return r
}

func respond(t *testing.T, w http.ResponseWriter, stopReason string, body any) {
	t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		t.Error(err)
	}
	w.Header().Set("Content-Type", "application/json")
	err = json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-haiku-5-5", "stop_reason": stopReason,
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "", "signature": "s"},
			map[string]any{"type": "text", "text": string(text)},
		},
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 20},
	})
	if err != nil {
		t.Error(err)
	}
}

func newAdvisor(t *testing.T, handler http.HandlerFunc) *Advisor {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New("test-key", "claude-haiku-5-5", slog.New(slog.DiscardHandler), option.WithBaseURL(server.URL))
}

func TestSuggestRecognized(t *testing.T) {
	a := newAdvisor(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		var request struct {
			Model        string
			Messages     []struct{ Content []struct{ Text string } }
			OutputConfig struct {
				Format struct {
					Type   string
					Schema struct {
						AdditionalProperties *bool
						Required             []string
					}
				}
			} `json:"output_config"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Error(err)
		}
		if request.Model != "claude-haiku-5-5" || request.Messages[0].Content[0].Text != `"samambaia"` {
			t.Errorf("request = %s", body)
		}
		if status, days := strings.Index(string(body), `"status"`), strings.Index(string(body), `"warm_days"`); status < 0 || status > days {
			t.Errorf("status must come first in the schema: %s", body)
		}
		format := request.OutputConfig.Format
		if format.Type != "json_schema" || format.Schema.AdditionalProperties == nil || *format.Schema.AdditionalProperties || len(format.Schema.Required) != 11 {
			t.Errorf("format = %+v", format)
		}
		respond(t, w, "end_turn", fern(map[string]any{"toxicity": "toxic"}))
	})
	advice, err := a.Suggest(t.Context(), "samambaia")
	if err != nil {
		t.Fatal(err)
	}
	r := advice.Routine
	if advice.Status != Recognized || r.WarmDays != 2 || r.CoolDays != 4 || r.PruningDays != 60 || !r.Toxic || r.Tips.Light == "" {
		t.Errorf("advice = %+v", advice)
	}
}

func TestSuggestOnlyTrustsAFinishedTurn(t *testing.T) {
	for _, reason := range []string{"max_tokens", "refusal", "schema_enforcement_failed"} {
		a := newAdvisor(t, func(w http.ResponseWriter, _ *http.Request) { respond(t, w, reason, fern(nil)) })
		if _, err := a.Suggest(t.Context(), "samambaia"); err == nil {
			t.Errorf("accepted a reply that stopped with %s", reason)
		}
	}
}

func TestSuggestRetriesOnce(t *testing.T) {
	var calls atomic.Int32
	a := newAdvisor(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if _, err := a.Suggest(t.Context(), "samambaia"); err == nil {
		t.Error("no error for a failing API")
	}
	if calls.Load() != 2 {
		t.Errorf("made %d calls, want 2", calls.Load())
	}
}

func TestSuggestGivesUpAfterTheTimeout(t *testing.T) {
	release := make(chan struct{})
	a := newAdvisor(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	a.timeout = 50 * time.Millisecond

	start := time.Now()
	if _, err := a.Suggest(t.Context(), "samambaia"); err == nil {
		t.Error("no error for a slow API")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %s", elapsed)
	}
}

func TestParse(t *testing.T) {
	jasmine := map[string]any{"common_name": "Jasmim-manga", "scientific_name": "Plumeria rubra"}
	tests := []struct {
		name  string
		reply map[string]any
		want  Status // empty when the reply must be refused
	}{
		{"recognized", fern(nil), Recognized},
		{"enum in another case", fern(map[string]any{"status": "Recognized", "toxicity": "Toxic"}), Recognized},
		{"no pruning", fern(map[string]any{"pruning_days": nil}), Recognized},
		{"unknown", fern(map[string]any{"status": "unknown"}), Unknown},
		{"ambiguous", fern(map[string]any{"status": "ambiguous", "options": []any{jasmine}}), Ambiguous},
		{"ambiguous without options", fern(map[string]any{"status": "ambiguous"}), ""},
		{"too many options", fern(map[string]any{"status": "ambiguous", "options": []any{jasmine, jasmine, jasmine, jasmine, jasmine}}), ""},
		{"option without a name", fern(map[string]any{"status": "ambiguous", "options": []any{map[string]any{}}}), ""},
		{"other status", fern(map[string]any{"status": "maybe"}), ""},
		{"no interval", fern(map[string]any{"warm_days": nil}), ""},
		{"interval too short", fern(map[string]any{"warm_days": 0}), ""},
		{"interval too long", fern(map[string]any{"cool_days": 91}), ""},
		{"pruning too often", fern(map[string]any{"pruning_days": 6}), ""},
		{"no water tip", fern(map[string]any{"water_tip": " "}), ""},
		{"long tip", fern(map[string]any{"light_tip": strings.Repeat("a", 201)}), ""},
		{"claims it is safe", fern(map[string]any{"toxicity": "safe"}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.reply)
			if err != nil {
				t.Fatal(err)
			}
			advice, err := parse(string(data))
			if advice.Status != tt.want || (err == nil) != (tt.want != "") {
				t.Errorf("got %q, %v; want %q", advice.Status, err, tt.want)
			}
		})
	}
	if _, err := parse("not json"); err == nil {
		t.Error("accepted invalid JSON")
	}
}
