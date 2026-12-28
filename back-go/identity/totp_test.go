package identity

import (
	"strings"
	"testing"
	"time"
)

func TestCodesFollowTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for moment, expected := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if code := totpCode(secret, moment/totpStep); code != expected {
			t.Errorf("%d: got %s, want %s", moment, code, expected)
		}
	}
}

func TestCodesOfTheNeighbouringStepsAreAccepted(t *testing.T) {
	secret, now := newTotpSecret(), time.Unix(1_800_000_000, 0)
	key, err := secretEncoding.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	for shift := int64(-2); shift <= 2; shift++ {
		step := now.Unix()/totpStep + shift
		_, matched := matchingStep(secret, totpCode(key, step), now)
		if matched != (shift >= -1 && shift <= 1) {
			t.Errorf("step %d: %v", shift, matched)
		}
	}
}

func TestProvisioningURI(t *testing.T) {
	uri := provisioningURI("ABC", "ana@compare.test", "Loja: São")
	if uri != "otpauth://totp/Loja%20%20S%C3%A3o:ana%40compare.test?secret=ABC&issuer=Loja%20%20S%C3%A3o" {
		t.Error(uri)
	}
	image, err := qrCode(uri)
	if err != nil || !strings.HasPrefix(image, "<?xml") || !strings.HasSuffix(image, "</svg>") {
		t.Error(err, image)
	}
}

func TestRecoveryCodes(t *testing.T) {
	code := newRecoveryCode()
	if compact := compactCode(" " + code + " "); len(code) != recoveryLength+1 || !isRecovery(compact) || isTotp(compact) {
		t.Error(code)
	}
}
