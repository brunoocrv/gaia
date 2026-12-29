package main

import (
	"bytes"
	"io"
)

// redactor hides secrets from everything written through it. HTTP errors need
// it, because Telegram's URLs carry the bot token.
type redactor struct {
	w       io.Writer
	secrets []string
}

func (r redactor) Write(p []byte) (int, error) {
	clean := p
	for _, secret := range r.secrets {
		if secret != "" {
			clean = bytes.ReplaceAll(clean, []byte(secret), []byte("[redacted]"))
		}
	}
	if _, err := r.w.Write(clean); err != nil {
		return 0, err
	}
	return len(p), nil
}
