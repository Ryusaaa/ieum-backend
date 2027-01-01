package bookimport

import (
	"strings"
)

var (
	initialRomanization = []string{
		"g", "kk", "n", "d", "tt", "r", "m", "b", "pp", "s",
		"ss", "", "j", "jj", "ch", "k", "t", "p", "h",
	}
	medialRomanization = []string{
		"a", "ae", "ya", "yae", "eo", "e", "yeo", "ye", "o", "wa",
		"wae", "oe", "yo", "u", "wo", "we", "wi", "yu", "eu", "ui", "i",
	}
	finalRomanization = []string{
		"", "k", "k", "k", "n", "n", "n", "t", "l", "k",
		"m", "p", "l", "l", "p", "l", "m", "p", "p", "t",
		"t", "ng", "t", "t", "k", "t", "p", "t",
	}
)

func RomanizeKorean(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r >= 0xAC00 && r <= 0xD7A3 {
			syllable := int(r - 0xAC00)
			initial := syllable / (21 * 28)
			medial := (syllable % (21 * 28)) / 28
			final := syllable % 28
			b.WriteString(initialRomanization[initial])
			b.WriteString(medialRomanization[medial])
			b.WriteString(finalRomanization[final])
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
