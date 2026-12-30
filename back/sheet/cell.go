package sheet

import (
	"math"
	"strconv"
	"strings"
)

const (
	formulaPrefixes = "=+-@\t\r"
	exactIntegers   = 1e15
)

type Cell any

func plainNumber(written string) bool {
	digits := false
	for _, letter := range written {
		digit := letter >= '0' && letter <= '9'
		if !digit && !strings.ContainsRune(" ()-.,+", letter) {
			return false
		}
		digits = digits || digit
	}
	return digits
}

func neutral(written string) string {
	if written != "" && strings.IndexByte(formulaPrefixes, written[0]) >= 0 && !plainNumber(written) {
		return "'" + written
	}
	return written
}

func Restore(written string) string {
	if len(written) > 1 && written[0] == '\'' && strings.IndexByte(formulaPrefixes, written[1]) >= 0 {
		return written[1:]
	}
	return written
}

func shown(number float64) string {
	if number == math.Trunc(number) && math.Abs(number) < exactIntegers {
		return strconv.FormatInt(int64(number), 10)
	}
	return strconv.FormatFloat(number, 'f', -1, 64)
}

func textOf(cell Cell) string {
	switch cell := cell.(type) {
	case string:
		return neutral(cell)
	case float64:
		return shown(cell)
	}
	return ""
}
