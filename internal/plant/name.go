package plant

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// maxIDLength keeps IDs small enough for Telegram's 64-byte callback data.
const maxIDLength = 32

// NameKey folds case, accents, hyphens and spacing so that names can be compared
// the way people type them.
func NameKey(name string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r == '-':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// NewID derives a readable ID from name, adding a number while taken reports a clash.
func NewID(name string, taken func(id string) bool) string {
	base := slug(name)
	id := truncateSlug(base, maxIDLength)
	for n := 2; taken(id); n++ {
		suffix := "-" + strconv.Itoa(n)
		id = truncateSlug(base, maxIDLength-len(suffix)) + suffix
	}
	return id
}

func slug(name string) string {
	words := strings.FieldsFunc(NameKey(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	if len(words) == 0 {
		return "plant"
	}
	return strings.Join(words, "-")
}

func truncateSlug(s string, limit int) string {
	if len(s) > limit {
		s = s[:limit]
	}
	return strings.TrimRight(s, "-")
}
