package site

import (
	"context"

	"aphel/access"
	"aphel/contracts/people"
	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/modules/site/blocks"
	"aphel/record"
	"aphel/schema"
)

const (
	canReadPages     access.Permission = "site.page.read"
	canPublishPages  access.Permission = "site.page.publish"
	canReadCustomers access.Permission = "site.customers.read"

	seedKey      = "seed_key"
	draftMark    = "draft_"
	longestKey   = 160
	longestDraft = 65_535
)

func coded(code, message, field, problem string) error {
	failure := fault.Field(message, field, problem)
	failure.Code = code
	return failure
}

func plainField(key, label string, kind field.Type, longest int) record.Field {
	made := record.Field{Key: key, Labels: field.Label(label), Type: kind}
	if longest > 0 {
		made.Config.MaxLength = &longest
	}
	return made
}

func writtenBy(writer string, made record.Field) record.Field {
	made.OwnerManaged, made.Writers = true, []string{writer}
	return made
}

func readOnly(made record.Field) record.Field {
	made.ReadOnly = true
	return made
}

func required(made record.Field) record.Field {
	made.Required = true
	return made
}

func options(made record.Field, values ...string) record.Field {
	for _, value := range values {
		made.Options = append(made.Options, field.Choice{Value: value, Labels: field.Label(value)})
	}
	return made
}

func publishedKeys(content ...record.Field) []record.Field {
	content = append(content,
		options(plainField(stateField, stateField, field.Select, 0), publication.Draft, publication.Published, publication.Withdrawn),
		plainField(publishedAt, publishedAt, field.DateTime, 0), plainField("revised_at", "revised_at", field.DateTime, 0),
	)
	for index := range content {
		content[index] = writtenBy(publication.Key, content[index])
	}
	return append(content, writtenBy(site.Key, plainField(seedKey, "Provisioning resource", field.Text, 0)))
}

func publishable(kind, title string, permission access.Permission, fields ...record.Field) *record.Entity {
	return &record.Entity{
		Type: kind, Table: schema.Table(kind), Storage: record.Managed, Generic: true, Title: title,
		Read: permission, Create: permission, Update: permission, Delete: permission, Fields: fields,
		Indexes: []record.Index{{Key: "target", Fields: []string{"target"}, Unique: true}},
	}
}

func moments() []record.Field {
	return []record.Field{
		readOnly(plainField("created_at", "created_at", field.DateTime, 0)), readOnly(plainField("updated_at", "updated_at", field.DateTime, 0)),
	}
}

func appearanceEntity() *record.Entity {
	fields := append([]record.Field{
		required(plainField("target", "Target", field.Text, longestKey)),
		plainField("draft_values", "Appearance draft", field.LongText, longestDraft),
	}, moments()...)
	published := []record.Field{plainField("values", "values", field.LongText, 0)}
	for _, key := range imageKeys {
		fields = append(fields, plainField(draftMark+key, key, field.Image, 0))
		published = append(published, plainField(key, key, field.Image, 0))
	}
	return publishable(site.AppearanceEntity, "target", canStyle, append(fields, publishedKeys(published...)...)...)
}

func designEntity() *record.Entity {
	fields := append([]record.Field{
		required(plainField("target", "Target", field.Text, longestKey)),
		required(options(plainField("kind", "Kind", field.Select, 0), site.DesignKinds...)),
		plainField("name", "Name", field.Text, longestKey),
		plainField("draft_content", "Draft content", field.LongText, longestDraft),
	}, moments()...)
	return publishable(site.DesignEntity, "name", canDesign, append(fields, publishedKeys(plainField("content", "content", field.LongText, longestDraft))...)...)
}

func customerEntity() *record.Entity {
	personal := func(key, label string, kind field.Type) record.Field {
		made := readOnly(plainField(key, label, kind, 0))
		made.Searchable, made.Personal = true, true
		return made
	}
	person := record.Lookup("person_id", field.Label("Person"), people.Record)
	return &record.Entity{
		Type: site.CustomerType, Event: site.CustomerType, Table: customersTable, Storage: record.Native, Title: "name", Read: canReadCustomers,
		DeletedColumn: "deleted_at",
		Traits:        record.Traits{record.PluralLabels: labelled("Site customers"), record.SingularLabels: labelled("Site customer")},
		Fields: []record.Field{
			personal("name", "Name", field.Text), personal("email", "Email", field.Email), readOnly(person),
			readOnly(plainField("email_verified_at", "Email verified at", field.DateTime, 0)),
			readOnly(plainField("last_login_at", "Last sign-in", field.DateTime, 0)),
			readOnly(plainField("created_at", "Created at", field.DateTime, 0)),
		},
	}
}

func checkAppearance(ctx context.Context, _ *database.Tx, write *record.Write) error {
	usable, err := enabled(ctx, publication.Key)
	if err != nil {
		return err
	}
	if !usable {
		return fault.New(fault.Validation, codeUnavailable, "enable publication to customize appearance")
	}
	if changed := write.Changed("target"); changed != nil && changed.Old != nil {
		return badAppearance("the appearance target cannot change")
	}
	if write.Values["target"] != siteTarget {
		return badAppearance("global appearance target must be site")
	}
	for _, key := range []string{"draft_values", "values"} {
		text, present := write.Values[key].(string)
		if !present {
			continue
		}
		content, err := blocks.Decode(text)
		if err != nil {
			return badAppearance("appearance must contain valid JSON")
		}
		values, err := checkedAppearance(content)
		if err != nil {
			return err
		}
		if err := knownTheme(ctx, textAt(values, "theme")); err != nil {
			return err
		}
	}
	return nil
}

func knownTheme(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	_, settings, err := settingsOf(ctx)
	if err != nil {
		return err
	}
	runtime, err := runtimeWith(ctx, filledRaw(settings.Theme))
	if err == nil && !runtime.installed(key) {
		err = badAppearance("the selected theme is not installed")
	}
	return err
}
