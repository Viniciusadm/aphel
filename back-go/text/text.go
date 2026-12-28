package text

import (
	"strings"
	"unicode"
)

var plainLetters = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")

func Plain(written string) string { return plainLetters.Replace(strings.ToLower(written)) }

var foldedLetters = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "Á", "a", "À", "a", "Â", "a", "Ã", "a", "Ä", "a", "ª", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "É", "e", "È", "e", "Ê", "e", "Ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "Í", "i", "Ì", "i", "Î", "i", "Ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "Ó", "o", "Ò", "o", "Ô", "o", "Õ", "o", "Ö", "o", "º", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "Ú", "u", "Ù", "u", "Û", "u", "Ü", "u", "ç", "c", "Ç", "c", "ñ", "n", "Ñ", "n")

func Fold(written string) string {
	return strings.ToLower(foldedLetters.Replace(strings.TrimRightFunc(written, unicode.IsSpace)))
}

func NormalizeName(written string) string {
	separated := strings.Map(func(letter rune) rune {
		if unicode.IsLetter(letter) || unicode.IsNumber(letter) {
			return letter
		}
		return ' '
	}, Fold(written))
	return strings.Join(strings.Fields(separated), " ")
}

func Truncate(written string, most int) string {
	letters := []rune(written)
	if len(letters) <= most {
		return written
	}
	return string(letters[:most]) + "…"
}

func Cut(written string, most int) string {
	letters := []rune(written)
	return string(letters[:min(len(letters), most)])
}

func Digits(written string) string {
	return strings.Map(func(letter rune) rune {
		if letter < '0' || letter > '9' {
			return -1
		}
		return letter
	}, written)
}
