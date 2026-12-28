package party

import (
	"strings"
	"unicode"

	"aphel/field"
	"aphel/native"
	"aphel/payload"
	"aphel/records"
)

const (
	phoneDigits     = 4
	fullPhoneDigits = 10
	longestDomain   = 253
)

func Country(text string) (any, error) {
	code := strings.ToUpper(text)
	if len(code) != 2 || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return nil, field.Problem("must be a two-letter ISO country code")
	}
	return code, nil
}

func Domain(text string) (any, error) {
	if domain := NormalizeDomain(text); domain != "" {
		return domain, nil
	}
	return nil, field.Problem("must be a valid domain, such as acme.com")
}

func NormalizeDomain(text string) string {
	host := strings.ToLower(strings.TrimSpace(text))
	if _, rest, found := strings.Cut(host, "://"); found {
		host = rest
	}
	if end := strings.IndexAny(host, "/?#"); end >= 0 {
		host = host[:end]
	}
	host, _, _ = strings.Cut(host[strings.LastIndexByte(host, '@')+1:], ":")
	host = strings.TrimPrefix(strings.TrimRight(host, "."), "www.")
	if len(host) > longestDomain || !strings.Contains(host, ".") {
		return ""
	}
	for label := range strings.SplitSeq(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") || strings.ContainsFunc(label, outsideDomain) {
			return ""
		}
	}
	return host
}

func outsideDomain(letter rune) bool {
	return letter != '-' && !unicode.IsLetter(letter) && !unicode.IsNumber(letter)
}

func WithAddress(parsers map[string]records.Parser) map[string]records.Parser {
	for key, longest := range map[string]int{
		"address_street": 255, "address_number": 32, "address_complement": 140, "address_district": 140,
		"address_city": 140, "address_state": 140, "address_postal_code": 32,
	} {
		parsers[key] = native.Text(longest)
	}
	parsers["address_country"] = Country
	return parsers
}

func SearchTerm(term string) string {
	term = strings.TrimSpace(term)
	digits := digitsOf(term)
	if len(digits) < phoneDigits || strings.Trim(term, "0123456789 +-().") != "" {
		return term
	}
	if len(digits) >= fullPhoneDigits {
		if number, err := field.NormalizePhone(term, country); err == nil {
			return number
		}
	}
	return digits
}

type Address struct {
	Street     payload.Optional[string] `json:"address_street"`
	Number     payload.Optional[string] `json:"address_number"`
	Complement payload.Optional[string] `json:"address_complement"`
	District   payload.Optional[string] `json:"address_district"`
	City       payload.Optional[string] `json:"address_city"`
	State      payload.Optional[string] `json:"address_state"`
	PostalCode payload.Optional[string] `json:"address_postal_code"`
	Country    payload.Optional[string] `json:"address_country"`
}
