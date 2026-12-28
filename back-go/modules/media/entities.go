package media

import (
	"aphel/access"
	"aphel/field"
	"aphel/record"
	"aphel/schema"

	"github.com/shopspring/decimal"
)

const (
	asset  = "media.asset"
	folder = "media.folder"

	canRead   access.Permission = "media.assets.read"
	canManage access.Permission = "media.assets.manage"
)

func text(key string, labels field.Labels, longest int) record.Field {
	return record.Field{Key: key, Labels: labels, Type: field.Text, Config: field.Config{MaxLength: &longest}}
}

func title(longest int) record.Field {
	name := text("name", field.Localized("Name", "Nome"), longest)
	name.Required, name.Searchable = true, true
	return name
}

func focal(key string, labels field.Labels) record.Field {
	lowest, highest, decimals := decimal.Zero, decimal.NewFromInt(100), 0
	return record.Field{Key: key, Labels: labels, Type: field.Number, Config: field.Config{Min: &lowest, Max: &highest, Decimals: &decimals}}
}

func entity(kind string, plural, singular field.Labels, parent string, fields ...record.Field) *record.Entity {
	return &record.Entity{
		Type: kind, Table: schema.Table(kind), Storage: record.Managed, Generic: true,
		Read: canRead, Create: canManage, Update: canManage, Delete: canManage, Title: "name",
		Traits: record.Traits{record.PrimaryType: nil, record.PluralLabels: plural, record.SingularLabels: singular},
		Fields: append(fields, record.Timestamps()...),
		References: []record.Reference{
			{Field: parent, Target: folder, OnDelete: record.Restrict},
		},
	}
}

func entities() []*record.Entity {
	alternative := text("alt", field.Localized("Alternative text", "Texto alternativo"), 300)
	alternative.Searchable = true
	return []*record.Entity{
		entity(folder, field.Localized("Media folders", "Pastas da mídia"), field.Localized("Folder", "Pasta"), "parent_id",
			title(80),
			text("parent_id", field.Localized("Parent folder", "Pasta pai"), 36),
		),
		entity(asset, field.Localized("Media files", "Arquivos da mídia"), field.Localized("File", "Arquivo"), "folder_id",
			title(160),
			record.Field{Key: "file", Labels: field.Localized("File", "Arquivo"), Type: field.File},
			text("content_type", field.Localized("Type", "Tipo"), 127),
			alternative,
			text("caption", field.Localized("Caption", "Legenda"), 300),
			text("credit", field.Localized("Credit", "Crédito"), 160),
			focal("focal_x", field.Localized("Horizontal focal point", "Ponto focal horizontal")),
			focal("focal_y", field.Localized("Vertical focal point", "Ponto focal vertical")),
			text("folder_id", field.Localized("Folder", "Pasta"), 36),
		),
	}
}
