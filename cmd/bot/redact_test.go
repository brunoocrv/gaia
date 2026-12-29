package main

import (
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"testing"
)

func TestRedactorHidesTheTokenInURLErrors(t *testing.T) {
	const token = "123456:AAH-secret_token"
	var out strings.Builder
	logger := slog.New(slog.NewTextHandler(redactor{w: &out, secrets: []string{token, ""}}, nil))

	logger.Error("poll", "err", &url.Error{Op: "Post", URL: "https://api.telegram.org/bot" + token + "/getUpdates", Err: errors.New("timeout")})

	if strings.Contains(out.String(), token) || !strings.Contains(out.String(), "[redacted]") {
		t.Errorf("log line: %s", out.String())
	}
}
