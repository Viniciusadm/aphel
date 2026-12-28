package formula

import (
	"strings"
	"unicode"

	"github.com/shopspring/decimal"
)

type tokenKind int

const (
	endToken tokenKind = iota
	numberToken
	textToken
	nameToken
	symbolToken
)

type token struct {
	kind  tokenKind
	text  string
	value any
	at    span
}

func (t *token) is(symbol string) bool { return t.kind == symbolToken && t.text == symbol }

func (t *token) describe() string {
	if t.kind == textToken {
		return "text"
	}
	return t.text
}

var (
	doubled = map[string]string{"==": "=", "!=": "!=", "<>": "!=", "<=": "<=", ">=": ">=", "&&": "and", "||": "or"}
	words   = map[string]bool{"and": true, "or": true, "not": true, "true": true, "false": true, "null": true}
	largest = decimal.New(1, most).Mul(decimal.NewFromFloat(7.9228162514264337593543950335))
)

func digit(letter rune) bool { return letter >= '0' && letter <= '9' }

func wordLetter(letter rune) bool {
	return letter == '_' || digit(letter) || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z'
}

func tokenize(source string) ([]token, *Error) {
	letters := []rune(source)
	var tokens []token
	for index := 0; index < len(letters); {
		if unicode.IsSpace(letters[index]) {
			index++
			continue
		}
		found, err := next(letters, index)
		if err != nil {
			return nil, err
		}
		index = found.at.end
		tokens = append(tokens, found)
	}
	return append(tokens, token{kind: endToken, at: span{len(letters), len(letters)}}), nil
}

func next(letters []rune, start int) (token, *Error) {
	letter := letters[start]
	following := rune(0)
	if start+1 < len(letters) {
		following = letters[start+1]
	}
	if symbol, ok := doubled[string([]rune{letter, following})]; ok {
		return token{kind: symbolToken, text: symbol, at: span{start, start + 2}}, nil
	}
	switch {
	case letter == '"' || letter == '\'':
		return readText(letters, start)
	case digit(letter) || letter == '.' && digit(following):
		return readNumber(letters, start)
	case letter == '!':
		return token{kind: symbolToken, text: "not", at: span{start, start + 1}}, nil
	case strings.ContainsRune("(),.+-*/=<>", letter):
		return token{kind: symbolToken, text: string(letter), at: span{start, start + 1}}, nil
	case wordLetter(letter):
		return readWord(letters, start), nil
	}
	return token{}, span{start, start + 1}.fail(codeUnexpectedCharacter, "unexpected character %q", letter)
}

func readText(letters []rune, start int) (token, *Error) {
	var written strings.Builder
	for index := start + 1; index < len(letters); index++ {
		switch letter := letters[index]; {
		case letter == '\\' && index+1 < len(letters):
			index++
			written.WriteRune(letters[index])
		case letter == letters[start]:
			return token{kind: textToken, value: written.String(), at: span{start, index + 1}}, nil
		default:
			written.WriteRune(letter)
		}
	}
	return token{}, span{start, len(letters)}.fail(codeUnterminatedString, "text is not closed")
}

func readNumber(letters []rune, start int) (token, *Error) {
	index, dotted := start, false
	for ; index < len(letters); index++ {
		if digit(letters[index]) {
			continue
		}
		if letters[index] != '.' || dotted || index+1 == len(letters) || !digit(letters[index+1]) {
			break
		}
		dotted = true
	}
	written, at := string(letters[start:index]), span{start, index}
	number, err := decimal.NewFromString(written)
	if err != nil || number.GreaterThan(largest) {
		return token{}, at.fail(codeInvalidNumber, "invalid number %s", written)
	}
	shown := strings.TrimLeft(written, "0")
	if shown == "" || shown[0] == '.' {
		shown = "0" + shown
	}
	return token{kind: numberToken, text: shown, value: fit(number), at: at}, nil
}

func readWord(letters []rune, start int) token {
	index := start
	for index < len(letters) && wordLetter(letters[index]) {
		index++
	}
	word, at := string(letters[start:index]), span{start, index}
	if lower := strings.ToLower(word); words[lower] {
		return token{kind: symbolToken, text: lower, at: at}
	}
	return token{kind: nameToken, text: word, at: at}
}
