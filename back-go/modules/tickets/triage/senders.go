package triage

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"aphel/contracts/messaging"
	"aphel/contracts/tickets"
	"aphel/module"
)

const (
	Enabled          = "triage_messages"
	OfficeAddresses  = "office_addresses"
	AutomaticSenders = "automatic_senders"
	UsualAutomatic   = "noreply\nno-reply\nno_reply\ndonotreply\ndo-not-reply\nnewsletter\nmarketing\nmailer\nnaoresponda\nnao-responda\nnao.responda\nnao_responda\nnaoresponder"
	bulkMessage      = "bulk_email"

	allow = "allow"
	block = "block"

	shortestPattern = 3
	longestPattern  = 255
	fewestDigits    = 8
)

func SenderRules(ctx context.Context) (messaging.SenderRules, error) {
	var rules messaging.SenderRules
	known, err := senders(ctx)
	for _, rule := range known {
		switch rule.Verdict {
		case block:
			rules.Blocked = append(rules.Blocked, rule.Pattern)
		case allow:
			rules.Allowed = append(rules.Allowed, rule.Pattern)
		}
	}
	return rules, err
}

func patterns(sender string) []string {
	sender = strings.ToLower(strings.TrimSpace(sender))
	known := []string{sender}
	if at := strings.LastIndex(sender, "@"); at >= 0 {
		known = append(known, sender[at:])
	}
	return known
}

func validPattern(pattern string) bool {
	pattern = strings.TrimSpace(pattern)
	if len(pattern) < shortestPattern || len(pattern) > longestPattern || strings.ContainsFunc(pattern, unicode.IsSpace) {
		return false
	}
	if _, domain, address := strings.Cut(pattern, "@"); address {
		return strings.Contains(domain, ".")
	}
	digits := 0
	for _, letter := range pattern {
		if letter >= '0' && letter <= '9' {
			digits++
		}
	}
	return digits >= fewestDigits
}

func AutomaticNames(settings module.Settings) []string {
	var names []string
	for _, name := range strings.FieldsFunc(settings.Text(AutomaticSenders), func(letter rune) bool { return letter == '\n' || letter == ',' }) {
		if name = strings.ToLower(strings.TrimRight(strings.TrimSpace(name), "@")); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func fromTheOffice(ctx context.Context, sender string) (bool, error) {
	if sender == "" {
		return false, nil
	}
	settings, err := module.SettingsOf(ctx, tickets.Key)
	if err != nil {
		return false, err
	}
	addresses := strings.FieldsFunc(settings.Text(OfficeAddresses), func(letter rune) bool { return strings.ContainsRune("\n,;", letter) })
	return slices.ContainsFunc(addresses, func(address string) bool {
		address = strings.TrimSpace(address)
		return address != "" && strings.EqualFold(address, sender)
	}), nil
}

func (r *Received) machine() string {
	if r.MessageType == bulkMessage {
		return bulkMail
	}
	name, _, address := strings.Cut(strings.ToLower(r.Sender), "@")
	if address && slices.ContainsFunc(r.Automatic, func(known string) bool { return strings.HasPrefix(name, known) }) {
		return automaticSender
	}
	return ""
}
