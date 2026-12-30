package site

import (
	"context"
	_ "embed"
	"maps"
	"strings"
	"sync"

	"aphel/contracts/site"
	"aphel/module"
)

var (
	//go:embed account_texts.json
	writtenAccountTexts []byte
	accountCatalog      = sync.OnceValue(func() map[string]object { return catalog(writtenAccountTexts) })
)

type accountPaths struct{ root, login, signup, logout, password, link, verify, close string }

func accountPathsIn(locale string) accountPaths {
	if strings.HasPrefix(locale, "pt") {
		return accountPaths{"conta", "entrar", "criar", "sair", "senha", "link", "verificar", "encerrar"}
	}
	return accountPaths{"account", "login", "signup", "logout", "password", "link", "verify", "close"}
}

func (p *accountPaths) addresses(prefix string) object {
	root := prefix + "/" + p.root
	return object{
		"home": root, "login": root + "/" + p.login, "signup": root + "/" + p.signup, "logout": root + "/" + p.logout,
		"password": root + "/" + p.password, "close": root + "/" + p.close,
	}
}

func (p *accountPaths) segments(path string) ([]string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if parts[0] != p.root {
		return nil, false
	}
	var found []string
	for _, part := range parts[1:] {
		if part != "" {
			found = append(found, part)
		}
	}
	return found, true
}

func accountTexts(locale string) object {
	if strings.HasPrefix(locale, "pt") {
		return maps.Clone(accountCatalog()["pt"])
	}
	return maps.Clone(accountCatalog()["en"])
}

func identifierLabels(ctx context.Context, locale string) ([]string, error) {
	sources, err := module.Extensions[*site.Identifier](ctx)
	if err != nil {
		return nil, err
	}
	usual := "en"
	if strings.HasPrefix(locale, "pt") {
		usual = "pt-BR"
	}
	var found []string
	for _, source := range sources {
		offered, err := source.Labels(ctx)
		if err != nil {
			return nil, err
		}
		for _, labels := range offered {
			for _, language := range append([]string{locale, usual}, sortedKeys(labels)...) {
				if label, known := labels[language]; known {
					found = append(found, label)
					break
				}
			}
		}
	}
	return found, nil
}

func signInTexts(ctx context.Context, locale string) (object, error) {
	texts := accountTexts(locale)
	labels, err := identifierLabels(ctx, locale)
	if err != nil {
		return nil, err
	}
	texts["login_identifier"] = texts["email"]
	if len(labels) == 0 {
		return texts, nil
	}
	portuguese := strings.HasPrefix(locale, "pt")
	or := " or "
	if portuguese {
		or = " ou "
	}
	names := strings.Join(append([]string{textAt(texts, "email")}, labels...), or)
	texts["invalid_login"] = "Wrong " + names + ", or password."
	if portuguese {
		texts["invalid_login"] = names + ", ou a senha, incorretos."
	}
	texts["login_identifier"], texts["identifiers"] = names, true
	return texts, nil
}

func identifyAccount(ctx context.Context, written string) (*site.Identity, error) {
	if strings.Contains(written, "@") {
		return nil, nil
	}
	sources, err := module.Extensions[*site.Identifier](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		if found, err := source.Identify(asSystem(ctx), written); err != nil || found != nil {
			return found, err
		}
	}
	return nil, nil
}
