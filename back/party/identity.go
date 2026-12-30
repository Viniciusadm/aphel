package party

import (
	"strings"

	contract "aphel/contracts/party"
	"aphel/field"
)

const (
	country = "BR"
	prefix  = "+55"
)

func NormalizeIdentifier(scheme, value string) string {
	if mask := contract.Mask(scheme); mask != "" {
		normalized, ok := mask.Normalize(value)
		if !ok {
			return ""
		}
		return normalized
	}
	return strings.ToUpper(strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z' {
			return letter
		}
		return -1
	}, value))
}

func digitsOf(value string) string {
	return strings.Map(func(letter rune) rune {
		if letter < '0' || letter > '9' {
			return -1
		}
		return letter
	}, value)
}

func mobileWithoutNine(raw string) string {
	national, brazilian := strings.CutPrefix(digitsOf(raw), "55")
	if !brazilian || len(national) != 10 || !strings.Contains("6789", national[2:3]) {
		return ""
	}
	phone, err := field.NormalizePhone(prefix+national[:2]+"9"+national[2:], country)
	if err != nil {
		return ""
	}
	return phone
}

func PhoneVariants(raw string) []string {
	phone, err := field.NormalizePhone(raw, country)
	if err != nil {
		if phone = mobileWithoutNine(raw); phone == "" {
			return nil
		}
		national := strings.TrimPrefix(phone, prefix)
		return []string{phone, prefix + national[:2] + national[3:]}
	}
	national, brazilian := strings.CutPrefix(phone, prefix)
	switch {
	case !brazilian:
	case len(national) == 10 && strings.Contains("6789", national[2:3]):
		return []string{phone, prefix + national[:2] + "9" + national[2:]}
	case len(national) == 11 && national[2] == '9':
		return []string{phone, prefix + national[:2] + national[3:]}
	}
	return []string{phone}
}
