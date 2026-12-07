package linkedin

import (
	"strings"
	"unicode"
)

// reserved are the characters LinkedIn's "little text" format gives a
// meaning to. In a post's commentary each one needs a backslash in front of
// it to show up as written. Left alone, they can cut the post short or get
// it rejected.
const reserved = `|{}@[]()<>#\*_~`

// EscapeText prepares plain post text for the commentary field.
//
// Every reserved character gets a backslash, with one exception: a hashtag
// such as #golang is left alone so LinkedIn still turns it into a link.
// A # counts as a hashtag when it starts a word and is followed by letters
// or digits. Mentions are not supported, so every @ is escaped.
func EscapeText(text string) string {
	var b strings.Builder
	b.Grow(len(text) + len(text)/8)

	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '#' && isHashtagStart(runes, i) {
			b.WriteRune(r)
			for i+1 < len(runes) && isTagRune(runes[i+1]) {
				i++
				b.WriteRune(runes[i])
			}
			continue
		}
		if strings.ContainsRune(reserved, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// isHashtagStart reports whether the # at position i begins a hashtag:
// not glued to the end of a word (as in "C#"), and followed by a letter or
// digit.
func isHashtagStart(runes []rune, i int) bool {
	if i > 0 && (isTagRune(runes[i-1]) || runes[i-1] == '#') {
		return false
	}
	return i+1 < len(runes) && isTagRune(runes[i+1])
}

func isTagRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
