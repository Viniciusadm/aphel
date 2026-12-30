package certificates

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/automation"
	"aphel/contracts/certificates"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const (
	canView   access.Permission = "certificates.view"
	canManage access.Permission = "certificates.manage"
	canUse    access.Permission = certificates.Use
)

var public = change.PublicResource{Key: "certificates.certificate", Payload: true}

var Module = module.Module{
	Key:         certificates.Key,
	Name:        "Digital certificates",
	Description: "A vault of A1 digital certificates (PKCS#12) per record: only the password given opens a file and its holder, read with the profiles that plugins contribute, must be the record's document, the private key stays encrypted, the holder, responsible person, authority and validity are read from it, expiry is announced to automations, and authorized modules and plugins sign with a record's certificate, each use audited",
	Permissions: []access.Definition{
		{Permission: canView, Roles: []string{"admin", "manager"}},
		{Permission: canManage, Roles: []string{"admin"}},
		{Permission: canUse, Roles: []string{"admin", "manager"}},
	},
	Tables:     []string{certificatesTable},
	Migrations: []module.Migration{{Version: 1, Description: "create certificates", File: "0001_create_certificates.sql"}},
	Routes:     routes,
	Jobs:       map[string]jobs.Handler{expiringJob: notifyExpiring},
	Schedules:  []jobs.Schedule{{Kind: expiringJob, Cron: "0 0 7 * * *", MaxAttempts: 1}},
	Public: []change.PublicEvent{
		{Type: eventAdded, Resource: public, Description: "An A1 certificate was stored for a record"},
		{Type: eventReplaced, Resource: public, Description: "A new A1 certificate replaced the one of a record"},
		{Type: eventRemoved, Resource: public, Description: "The A1 certificate of a record was removed"},
		{Type: eventExpiring, Resource: public, Description: "The A1 certificate of a record expires in 30, 15, 7 or 1 day"},
		{Type: eventExpired, Resource: public, Description: "The A1 certificate of a record expired"},
	},
	Lifecycle: module.Lifecycle{
		Purge: purge,
		Export: func(ctx context.Context) (any, error) {
			total, err := countAll(ctx)
			return map[string]any{"certificates_total": total, "private_keys": "never exported"}, err
		},
	},
	Extensions: append(operations,
		identities{},
		&record.Hooks{Purged: forget},
		automation.OnEvent(eventExpiring, "Certificado digital perto de vencer", "Quando faltam 30, 15, 7 ou 1 dia para o certificado A1 do registro vencer"),
		automation.OnEvent(eventExpired, "Certificado digital vencido", "Quando o certificado A1 do registro vence"),
		automation.OnEvent(eventReplaced, "Certificado digital trocado", "Quando um novo certificado A1 substitui o do registro"),
	),
}
