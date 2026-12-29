package main

import (
	"bytes"
	"io"
)

// redactor hides a secret from everything written through it. HTTP errors need
// it, because Telegram's URLs carry the bot token.
type redactor struct {
	w      io.Writer
	secret string
}

func (r redactor) Write(p []byte) (int, error) {
	clean := bytes.ReplaceAll(p, []byte(r.secret), []byte("[redacted]"))
	if _, err := r.w.Write(clean); err != nil {
		return 0, err
	}
	return len(p), nil
}
