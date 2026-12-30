package assistant

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

const (
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	codeLength   = 8
)

var startCommands = []string{"/start", "/vincular", "/link"}

func newCode() string {
	chosen := make([]byte, codeLength)
	_, _ = rand.Read(chosen)
	for index, value := range chosen {
		chosen[index] = codeAlphabet[int(value)%len(codeAlphabet)]
	}
	return string(chosen)
}

func normalizedCode(written string) string {
	code := strings.Map(func(letter rune) rune {
		switch {
		case letter >= 'a' && letter <= 'z':
			return letter - 'a' + 'A'
		case letter >= 'A' && letter <= 'Z', letter >= '0' && letter <= '9':
			return letter
		}
		return -1
	}, written)
	if len(code) != codeLength || strings.Trim(code, codeAlphabet) != "" {
		return ""
	}
	return code
}

func hashOf(code string) string {
	digest := sha256.Sum256([]byte(code))
	return hex.EncodeToString(digest[:])
}

func commandIn(body string) string {
	words := strings.Fields(body)
	if len(words) == 0 || !strings.HasPrefix(words[0], "/") {
		return ""
	}
	name, _, _ := strings.Cut(words[0], "@")
	return strings.ToLower(name)
}

func startCode(body string) (code string, attempted bool) {
	words := strings.Fields(body)
	if !slices.Contains(startCommands, commandIn(body)) || len(words) < 2 {
		return "", false
	}
	return normalizedCode(words[1]), true
}
