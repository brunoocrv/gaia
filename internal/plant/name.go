package plant

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// maxSlugLength keeps slugs small enough for Telegram's 64-byte callback data.
const maxSlugLength = 32

// nameConnectors stay lower-case inside a Portuguese name.
var nameConnectors = []string{"a", "com", "da", "das", "de", "do", "dos", "e"}

// DisplayName tidies a typed name for people to read: "costela-de-adão" becomes
// "Costela de Adão".
func DisplayName(typed string) string {
	words := strings.FieldsFunc(typed, func(r rune) bool {
		return unicode.IsSpace(r) || r == '-' || r == '_'
	})
	for i, word := range words {
		if i > 0 && slices.Contains(nameConnectors, strings.ToLower(word)) {
			words[i] = strings.ToLower(word)
			continue
		}
		first, size := utf8.DecodeRuneInString(word)
		words[i] = string(unicode.ToUpper(first)) + word[size:]
	}
	return strings.Join(words, " ")
}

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

// NewSlug derives a unique slug from name, adding a number while taken reports a clash.
func NewSlug(name string, taken func(slug string) bool) string {
	base := slugify(name)
	slug := truncateSlug(base, maxSlugLength)
	for n := 2; taken(slug); n++ {
		suffix := "-" + strconv.Itoa(n)
		slug = truncateSlug(base, maxSlugLength-len(suffix)) + suffix
	}
	return slug
}

func slugify(name string) string {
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
