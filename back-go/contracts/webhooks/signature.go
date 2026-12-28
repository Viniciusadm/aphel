package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"aphel/clock"
	"aphel/outbound"
)

func Headers(delivery, event, secret, body string) []outbound.Header {
	signature := ""
	if secret != "" {
		at := strconv.FormatInt(clock.Now().Unix(), 10)
		digest := hmac.New(sha256.New, []byte(secret))
		digest.Write([]byte(at + "." + body))
		signature = "t=" + at + ",v1=" + hex.EncodeToString(digest.Sum(nil))
	}
	return []outbound.Header{{Name: "X-Aphel-Delivery", Value: delivery}, {Name: "X-Aphel-Event", Value: event}, {Name: "X-Aphel-Signature", Value: signature}}
}
