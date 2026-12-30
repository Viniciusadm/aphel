package sso

import (
	"fmt"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/module"
)

const (
	ClientID     = "client_id"
	ClientSecret = "client_secret"
	Domains      = "domains"
	RequireSSO   = "require_sso"

	mostDomains   = 50
	longestDomain = 253
	longestLabel  = 63
)

var LoginSettings = []module.Setting{
	{Key: ClientID, Label: "Client ID", Kind: module.Text, Required: true, Help: "Identificador do aplicativo cadastrado no provedor"},
	{Key: ClientSecret, Label: "Client secret", Kind: module.Secret, Required: true, Help: "Segredo do aplicativo; fica cifrado e nunca é exibido de novo"},
	{Key: Domains, Label: "Domínios de e-mail", Kind: module.LongText, Help: "Domínios que entram pelo login único, separados por vírgula (ex.: empresa.com.br). Vazio = o botão não aparece no login"},
	{Key: RequireSSO, Label: "Exigir login único", Kind: module.Boolean, Default: false, Help: "Recusa o login por senha de e-mails desses domínios"},
}

type Login struct {
	ClientID string
	Domains  []string
	Required bool
}

func LoginOf(settings module.Settings) Login {
	return Login{settings.Text(ClientID), parseDomains(settings.Text(Domains)), settings.Flag(RequireSSO)}
}

func (l Login) Covers(email string) bool {
	domain, ok := EmailDomain(email)
	return ok && slices.Contains(l.Domains, domain)
}

func (l Login) Refuses(email string) bool { return len(l.Domains) > 0 && !l.Covers(email) }

func EmailDomain(email string) (string, bool) {
	email = strings.TrimSpace(email)
	at := strings.LastIndex(email, "@")
	if at < 1 || at == len(email)-1 {
		return "", false
	}
	return lowerASCII(email[at+1:]), true
}

func lowerASCII(text string) string {
	return strings.Map(func(letter rune) rune {
		if letter >= 'A' && letter <= 'Z' {
			return letter + 'a' - 'A'
		}
		return letter
	}, text)
}

func parseDomains(written string) []string {
	domains := []string{}
	for _, one := range strings.FieldsFunc(written, func(letter rune) bool { return strings.ContainsRune(",;\n \t", letter) }) {
		if domain := lowerASCII(strings.TrimLeft(strings.TrimSpace(one), "@")); domain != "" {
			domains = append(domains, domain)
		}
	}
	slices.Sort(domains)
	return slices.Compact(domains)
}

func validDomain(domain string) bool {
	if len(domain) > longestDomain || !strings.Contains(domain, ".") {
		return false
	}
	for label := range strings.SplitSeq(domain, ".") {
		if label == "" || len(label) > longestLabel || label[0] == '-' || label[len(label)-1] == '-' || strings.ContainsFunc(label, outsideLabel) {
			return false
		}
	}
	return true
}

func outsideLabel(letter rune) bool {
	return !(letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z' || letter >= '0' && letter <= '9' || letter == '-')
}

func CheckLogin(settings map[string]any) []fault.Violation {
	login := LoginOf(settings)
	var found fault.Problems
	if len(login.Domains) > mostDomains {
		found.Check(Domains, fmt.Sprintf("informe no máximo %d domínios", mostDomains))
	}
	if index := slices.IndexFunc(login.Domains, func(domain string) bool { return !validDomain(domain) }); index >= 0 {
		found.Check(Domains, "domínio inválido: "+login.Domains[index])
	}
	if login.Required && len(login.Domains) == 0 {
		found.Check(RequireSSO, "informe os domínios antes de exigir o login único")
	}
	return found
}
