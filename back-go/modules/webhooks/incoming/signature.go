package incoming

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const (
	usualTolerance    = 300
	shortestTolerance = 30
	longestTolerance  = 86_400
	mostSignatures    = 5
	longestSignature  = 256

	signatureMissing   = "the X-Aphel-Signature header is required"
	signatureMalformed = "the X-Aphel-Signature header must look like t=<unix>,v1=<hex>"
	signatureOutside   = "the signature timestamp is outside the accepted window"
	signatureMismatch  = "the signature does not match the request body"
)

type signature struct {
	at      int64
	digests [][]byte
}

func parseSignature(header string) (*signature, bool) {
	parsed, dated := &signature{}, false
	for part := range strings.SplitSeq(header, ",") {
		name, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(name) {
		case "t":
			at, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, false
			}
			parsed.at, dated = at, true
		case "v1":
			if len(parsed.digests) == mostSignatures {
				continue
			}
			digest, err := hex.DecodeString(value)
			if err != nil || value == "" || len(value) > longestSignature {
				return nil, false
			}
			parsed.digests = append(parsed.digests, digest)
		}
	}
	return parsed, dated && len(parsed.digests) > 0
}

func (s *signature) key() string {
	return "signature:" + strconv.FormatInt(s.at, 10) + ":" + hex.EncodeToString(s.digests[0])
}

func verify(secret, header string, body []byte, now time.Time, tolerance int) (verified *signature, problem string) {
	if header = strings.TrimSpace(header); header == "" {
		return nil, signatureMissing
	}
	parsed, valid := parseSignature(header)
	if !valid {
		return nil, signatureMalformed
	}
	if age := now.Unix() - parsed.at; max(age, -age) > int64(tolerance) {
		return nil, signatureOutside
	}
	digest := hmac.New(sha256.New, []byte(secret))
	digest.Write([]byte(strconv.FormatInt(parsed.at, 10) + "."))
	digest.Write(body)
	expected := digest.Sum(nil)
	for _, candidate := range parsed.digests {
		if hmac.Equal(expected, candidate) {
			return parsed, ""
		}
	}
	return nil, signatureMismatch
}
