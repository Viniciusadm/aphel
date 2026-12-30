package field

import (
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

type Mask string

type normalizer func(text string) (string, bool)

var MaskNames = []string{"cpf", "cnpj", "cpf_cnpj", "cep", "uf", "ibge_city", "ibge_state", "ncm", "cest", "cfop", "gtin", "time", "digits", "percent"}

var masks = map[Mask]normalizer{
	"cpf":        func(text string) (string, bool) { return cpf(digits(text)) },
	"cnpj":       func(text string) (string, bool) { return cnpj(alphanumeric(text)) },
	"cpf_cnpj":   cpfOrCNPJ,
	"cep":        fixed(8),
	"uf":         state,
	"ibge_city":  fixed(7),
	"ibge_state": fixed(2),
	"ncm":        fixed(8),
	"cest":       fixed(7),
	"cfop":       cfop,
	"gtin":       gtin,
	"time":       hour,
	"digits":     onlyDigits,
	"percent":    percent,
}

func (m Mask) Known() bool { return masks[m] != nil }

func (m Mask) Normalize(text string) (string, bool) { return masks[m](text) }

func kept(text string, keep func(rune) bool) string {
	return strings.Map(func(letter rune) rune {
		if keep(letter) {
			return letter
		}
		return -1
	}, text)
}

func isDigit(letter rune) bool { return letter >= '0' && letter <= '9' }

func isAlphanumeric(letter rune) bool {
	return isDigit(letter) || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z'
}

func digits(text string) string { return kept(text, isDigit) }

func alphanumeric(text string) string { return strings.ToUpper(kept(text, isAlphanumeric)) }

func separated(text, allowed string) bool {
	return !strings.ContainsFunc(strings.TrimSpace(text), func(letter rune) bool {
		return !isDigit(letter) && !strings.ContainsRune(allowed, letter)
	})
}

const separators = ".-/ "

func fixed(length int) normalizer {
	return func(text string) (string, bool) {
		code := digits(text)
		return code, separated(text, separators) && len(code) == length
	}
}

func onlyDigits(text string) (string, bool) {
	code := digits(text)
	return code, separated(text, separators) && code != ""
}

func repeated(code string) bool { return strings.Count(code, code[:1]) == len(code) }

func cpfOrCNPJ(text string) (string, bool) {
	if cleaned := alphanumeric(text); len(cleaned) == 11 {
		return cpf(cleaned)
	}
	return cnpj(alphanumeric(text))
}

func cpf(code string) (string, bool) {
	if len(code) != 11 || digits(code) != code || repeated(code) {
		return "", false
	}
	return code, cpfDigit(code[:9]) == code[9] && cpfDigit(code[:10]) == code[10]
}

func cpfDigit(code string) byte {
	sum := 0
	for index := range len(code) {
		sum += int(code[index]-'0') * (len(code) + 1 - index)
	}
	return byte('0' + sum*10%11%10)
}

func cnpj(code string) (string, bool) {
	if len(code) != 14 || digits(code[12:]) != code[12:] || repeated(code) {
		return "", false
	}
	return code, cnpjDigit(code[:12]) == code[12] && cnpjDigit(code[:13]) == code[13]
}

func cnpjDigit(code string) byte {
	sum := 0
	for index := range len(code) {
		sum += int(code[index]-'0') * (2 + (len(code)-1-index)%8)
	}
	if rest := sum % 11; rest >= 2 {
		return byte('0' + 11 - rest)
	}
	return '0'
}

func CompleteCNPJ(base string) (string, bool) {
	if len(base) != 12 || kept(base, isAlphanumeric) != base {
		return "", false
	}
	base = strings.ToUpper(base)
	base += string(cnpjDigit(base))
	return cnpj(base + string(cnpjDigit(base)))
}

var states = strings.Fields("AC AL AP AM BA CE DF ES GO MA MT MS MG PA PB PR PE PI RJ RN RS RO RR SC SP SE TO")

func state(text string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(text))
	return code, slices.Contains(states, code)
}

func cfop(text string) (string, bool) {
	code, ok := fixed(4)(text)
	return code, ok && code[0] >= '1' && code[0] <= '7'
}

func gtin(text string) (string, bool) {
	code := digits(text)
	return code, slices.Contains([]int{8, 12, 13, 14}, len(code))
}

func hour(text string) (string, bool) {
	code := digits(text)
	if !separated(text, separators+":") || len(code) != 4 {
		return "", false
	}
	hours, _ := strconv.Atoi(code[:2])
	minutes, _ := strconv.Atoi(code[2:])
	return code[:2] + ":" + code[2:], hours < 24 && minutes < 60 || hours == 24 && minutes == 0
}

func percent(text string) (string, bool) {
	number, ok := parseDecimal(strings.ReplaceAll(strings.TrimSpace(text), ",", "."))
	valid := ok && !strings.ContainsAny(text, "eE") && !number.IsNegative() && !number.GreaterThan(decimal.NewFromInt(100)) && -number.Exponent() <= 2
	return number.String(), valid
}
