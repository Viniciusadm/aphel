package identity

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

const (
	totpDigits   = 6
	totpModulus  = 1_000_000
	totpStep     = 30
	totpSkew     = 1
	secretBytes  = 20
	quietModules = 4
	smallestCode = 220

	recoveryCodes    = 10
	recoveryLength   = 10
	recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
)

var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTotpSecret() string {
	secret := make([]byte, secretBytes)
	rand.Read(secret)
	return secretEncoding.EncodeToString(secret)
}

func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	digest := hmac.New(sha1.New, secret)
	digest.Write(counter[:])
	sum := digest.Sum(nil)
	number := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&0xf:]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, number%totpModulus)
}

func matchingStep(secret, code string, now time.Time) (step int64, matched bool) {
	key, err := secretEncoding.DecodeString(secret)
	if err != nil {
		return 0, false
	}
	current := now.Unix() / totpStep
	for step := current - totpSkew; step <= current+totpSkew; step++ {
		if subtle.ConstantTimeCompare([]byte(totpCode(key, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func provisioningURI(secret, account, issuer string) string {
	encode := func(text string) string { return strings.ReplaceAll(url.QueryEscape(text), "+", "%20") }
	issuer = encode(strings.ReplaceAll(issuer, ":", " "))
	return "otpauth://totp/" + issuer + ":" + encode(strings.ReplaceAll(account, ":", "")) + "?secret=" + secret + "&issuer=" + issuer
}

func qrCode(content string) (string, error) {
	code, err := qr.Encode(content, qr.M)
	if err != nil {
		return "", err
	}
	modules := code.Size + 2*quietModules
	unit := (smallestCode + modules - 1) / modules
	side := modules * unit
	var image strings.Builder
	fmt.Fprintf(&image, `<?xml version="1.0" standalone="yes"?><svg xmlns="http://www.w3.org/2000/svg" version="1.1" width="%[1]d" height="%[1]d" viewBox="0 0 %[1]d %[1]d" shape-rendering="crispEdges">`+
		`<rect x="0" y="0" width="%[1]d" height="%[1]d" fill="#fff"/><path fill="#000" d="`, side)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				left, top := (x+quietModules)*unit, (y+quietModules)*unit
				fmt.Fprintf(&image, "M%d %dh%dv%dH%dV%d", left, top, unit, unit, left, top)
			}
		}
	}
	image.WriteString(`"/></svg>`)
	return image.String(), nil
}

func newRecoveryCode() string {
	letters := make([]byte, 0, recoveryLength)
	fair := byte(256 / len(recoveryAlphabet) * len(recoveryAlphabet))
	for drawn := make([]byte, 1); len(letters) < recoveryLength; {
		if rand.Read(drawn); drawn[0] < fair {
			letters = append(letters, recoveryAlphabet[int(drawn[0])%len(recoveryAlphabet)])
		}
	}
	return string(letters[:recoveryLength/2]) + "-" + string(letters[recoveryLength/2:])
}

func compactCode(code string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(code), ""), "-", "")
}

func isTotp(code string) bool {
	return len(code) == totpDigits && strings.Trim(code, "0123456789") == ""
}

func isRecovery(code string) bool {
	return len(code) == recoveryLength && strings.Trim(code, "abcdefghijklmnopqrstuvwxyz0123456789") == ""
}
