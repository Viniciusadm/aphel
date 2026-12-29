package email

import (
	"testing"

	"aphel/contracts/sso"
	"aphel/fault"
	"aphel/oauth"
)

func TestARefusedConsentTellsACodeTheScreenKnows(t *testing.T) {
	for expected, refused := range map[string]error{
		oauth.CodeProviderUnavailable: fault.New(fault.Configuration, "", "the provider is unavailable"),
		sso.CodeNotConfigured:         fault.New(fault.Configuration, sso.CodeNotConfigured, "x"),
		codeTaken:                     fault.New(fault.Conflict, "anything", "x"),
		codeConnectFailed:             fault.New(fault.Validation, "Not A Code", "x"),
	} {
		if found := shownCode(refused); found != expected {
			t.Errorf("%v: got %q, want %q", refused, found, expected)
		}
	}
}
