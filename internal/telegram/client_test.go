package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"
)

// TestConversationOverHTTP runs the bot against a fake Telegram server, to check
// the requests and updates as they travel in JSON.
func TestConversationOverHTTP(t *testing.T) {
	const group = `"chat": {"id": -100, "type": "supergroup"}`
	from := `"from": {"id": 1, "first_name": "Bruno"}`
	updates := make(chan string, 3)
	type call struct{ method, body string }
	calls := make(chan call, 10)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := path.Base(r.URL.Path)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		result := `true`
		switch method {
		case "getUpdates":
			select {
			case u := <-updates:
				result = "[" + u + "]"
			case <-r.Context().Done():
				return
			}
		case "sendMessage", "editMessageText":
			result = `{"message_id": 7, "date": 1, ` + group + `}`
			calls <- call{method, string(body)}
		default:
			calls <- call{method, string(body)}
		}
		fmt.Fprintf(w, `{"ok": true, "result": %s}`, result)
	}))
	defer server.Close()
	next := func(method string, fragments ...string) string {
		t.Helper()
		select {
		case c := <-calls:
			if c.method != method {
				t.Fatalf("got %s %s, want %s", c.method, c.body, method)
			}
			for _, f := range fragments {
				if !strings.Contains(c.body, f) {
					t.Errorf("%s lacks %s:\n%s", method, f, c.body)
				}
			}
			return c.body
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s", method)
			return ""
		}
	}

	c := newChat(t)
	client, err := NewClient("123456789:"+strings.Repeat("a", 35), slog.New(slog.DiscardHandler), telego.WithAPIServer(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	c.bot.api = client
	ctx, cancel := context.WithCancel(t.Context())
	polled, err := Poll(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { c.bot.Run(ctx, polled); close(done) }()

	updates <- `{"update_id": 1, "message": {"message_id": 5, "date": 1, "text": "/hoje", ` + from + `, ` + group + `}}`
	sent := next("sendMessage", `"chat_id":-100`, `"parse_mode":"HTML"`, `"callback_data":"water:gardenia"`)
	var message struct {
		ReplyMarkup json.RawMessage `json:"reply_markup"`
	}
	if err := json.Unmarshal([]byte(sent), &message); err != nil {
		t.Fatal(err)
	}

	updates <- `{"update_id": 2, "callback_query": {"id": "q", "chat_instance": "c", "data": "water:gardenia", ` + from + `,
		"message": {"message_id": 7, "date": 1, "reply_markup": ` + string(message.ReplyMarkup) + `, ` + group + `}}}`
	next("answerCallbackQuery", "Registrado.")
	next("editMessageText", `"message_id":7`, "regada por Bruno", `"callback_data":"undo:`, `"callback_data":"water:lavanda"`)

	// A plain text must not carry an empty reply_markup, which Telegram refuses.
	updates <- `{"update_id": 3, "message": {"message_id": 8, "date": 1, "text": "/regar", ` + from + `, ` + group + `}}`
	if body := next("sendMessage", "Use assim"); strings.Contains(body, "reply_markup") {
		t.Errorf("plain text with reply_markup: %s", body)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the bot did not stop")
	}
}
