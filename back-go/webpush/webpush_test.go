package webpush

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"
	"time"
)

func bytesOf(t *testing.T, text string) []byte {
	t.Helper()
	content, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestSealFollowsTheExampleOfTheStandard(t *testing.T) {
	private, err := ecdh.P256().NewPrivateKey(bytesOf(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealWith(private, bytesOf(t, "DGv6ra1nlYgDCS1FRnbzlw"),
		bytesOf(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		bytesOf(t, "BTBZMqHH6r4Tts7J_aSIgg"), []byte("When I grow up, I want to be a watermelon"))
	expected := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if err != nil || base64.RawURLEncoding.EncodeToString(sealed) != expected {
		t.Error(base64.RawURLEncoding.EncodeToString(sealed), err)
	}
}

func TestAuthorizationIsSignedByTheKey(t *testing.T) {
	encoded, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	key, err := parseKey(encoded)
	if err != nil {
		t.Fatal(err)
	}
	header, err := key.authorization("https://fcm.googleapis.com/fcm/send/x", "https://a.b/", time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	token, public, _ := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	at := strings.LastIndex(token, ".")
	signature, digest := bytesOf(t, token[at+1:]), sha256.Sum256([]byte(token[:at]))
	if public != key.Public() || Length(public) != PublicKeyLength ||
		!ecdsa.Verify(&key.private.PublicKey, digest[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Error(header)
	}
	if claims := string(bytesOf(t, strings.Split(token, ".")[1])); claims != `{"aud":"https://fcm.googleapis.com","exp":43200,"sub":"https://a.b"}` {
		t.Error(claims)
	}
}

func TestKnownServices(t *testing.T) {
	for endpoint, known := range map[string]bool{
		"https://fcm.googleapis.com/x": true, "https://web.push.apple.com": true, "https://WNS2.notify.windows.com:443/w": true,
		"http://fcm.googleapis.com/x": false, "https://evilfcm.googleapis.com.x": false, "https://xpush.apple.com": false,
		"https://a@fcm.googleapis.com/": false, "https://": false,
	} {
		if KnownService(endpoint) != known {
			t.Error(endpoint)
		}
	}
}
