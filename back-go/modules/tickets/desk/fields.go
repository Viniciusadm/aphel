package desk

import (
	"aphel/field"
	"aphel/record"
)

func Declared(key, english, portuguese string, kind field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: kind}
}

func Searched(declared record.Field) record.Field {
	declared.Searchable = true
	return declared
}

func Chosen(key, english, portuguese string, options ...field.Choice) record.Field {
	declared := Declared(key, english, portuguese, field.Select)
	declared.Options = options
	return declared
}

func Option(value, english, portuguese string) field.Choice {
	return field.Choice{Value: value, Labels: field.Localized(english, portuguese)}
}

func ChannelField() record.Field {
	return Chosen("channel", "Channel", "Canal",
		Option("whatsapp", "WhatsApp", "WhatsApp"), Option("telegram", "Telegram", "Telegram"), Option("email", "Email", "E-mail"),
		Option("phone", "Phone", "Telefone"), Option("web", "Web", "Site"), Option("internal", "Internal", "Interno"), Option(OtherOrigin, "Other", "Outro"),
	)
}
