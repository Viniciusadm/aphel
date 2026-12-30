package redaction

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

type SubjectKind string

const (
	Email    SubjectKind = "email"
	Phone    SubjectKind = "phone"
	Document SubjectKind = "document"
	Text     SubjectKind = "text"
)

func (SubjectKind) Choices() []string {
	return []string{string(Email), string(Phone), string(Document), string(Text)}
}

type Subject struct {
	Kind   SubjectKind
	Email  string
	Phone  string
	Digits string
	Text   string
}

func (s *Subject) canonical() string {
	return cmp.Or(s.Email, s.Phone, s.Digits, strings.ToLower(s.Text))
}

func (s *Subject) Label() string {
	switch s.Kind {
	case Email:
		return MaskEmail(s.Email)
	case Phone:
		return maskDigits(cmp.Or(s.Phone, s.Digits))
	case Document:
		return maskDigits(s.Digits)
	}
	return maskText(s.Text)
}

func (s *Subject) Hash() string {
	sum := sha256.Sum256([]byte(string(s.Kind) + ":" + s.canonical()))
	return hex.EncodeToString(sum[:])
}

func (s *Subject) PhoneDigits() []string {
	var numbers []string
	if s.Digits != "" {
		numbers = append(numbers, s.Digits)
	}
	if international := strings.TrimLeft(s.Phone, "+"); international != "" && international != s.Digits {
		numbers = append(numbers, international)
	}
	return numbers
}

func maskPart(value string) string {
	_, size := utf8.DecodeRuneInString(value)
	return value[:size] + "***"
}

func MaskEmail(email string) string {
	local, domain, found := strings.Cut(email, "@")
	if !found {
		return maskText(email)
	}
	host, suffix := domain, ""
	if at := strings.LastIndex(domain, "."); at >= 0 {
		host, suffix = domain[:at], domain[at:]
	}
	return maskPart(local) + "@" + maskPart(host) + suffix
}

func digitsOf(value string) string {
	return strings.Map(func(letter rune) rune {
		if letter < '0' || letter > '9' {
			return -1
		}
		return letter
	}, value)
}

func maskDigits(value string) string {
	digits := digitsOf(value)
	return "***" + digits[max(0, len(digits)-4):]
}

func maskText(value string) string {
	words := strings.Fields(value)
	for index, word := range words {
		words[index] = maskPart(word)
	}
	return strings.Join(words, " ")
}
