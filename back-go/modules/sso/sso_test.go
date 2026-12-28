package sso

import (
	"errors"
	"testing"

	"aphel/contracts/sso"
	"aphel/fault"
)

func TestSafeRedirectStaysInside(t *testing.T) {
	for path, kept := range map[string]bool{"/people?a=1": true, "//evil": false, "/\\evil": false, "https://x": false, "/a\nb": false, "": false} {
		if (safeRedirect(&path) != nil) != kept {
			t.Error(path)
		}
	}
}

func TestShownCodes(t *testing.T) {
	for code, err := range map[string]error{
		sso.CodeNoAccount: sso.Refused(sso.CodeNoAccount, "x"), sso.CodeFailed: errors.New("x"), "provider_unavailable": fault.New(fault.Configuration, "", "x"),
		sso.CodeRateLimited: fault.Limited("x", 1, nil),
	} {
		if sso.ShownCode(err) != code {
			t.Error(code, sso.ShownCode(err))
		}
	}
}

func TestLoginSettings(t *testing.T) {
	login := sso.LoginOf(map[string]any{"domains": "@B.com, a.com;b.com"})
	if len(login.Domains) != 2 || !login.Covers("x@B.COM") || !login.Refuses("x@c.com") {
		t.Error(login)
	}
	if found := sso.CheckLogin(map[string]any{"domains": "a_b.com"}); len(found) != 1 || found[0].Message != "domínio inválido: a_b.com" {
		t.Error(found)
	}
}
