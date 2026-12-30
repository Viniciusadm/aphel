package field

import "slices"

type Type string

const (
	Text        Type = "text"
	LongText    Type = "long_text"
	Number      Type = "number"
	Currency    Type = "currency"
	Date        Type = "date"
	DateTime    Type = "datetime"
	Select      Type = "select"
	MultiSelect Type = "multi_select"
	Checkbox    Type = "checkbox"
	URL         Type = "url"
	Email       Type = "email"
	Phone       Type = "phone"
	User        Type = "user"
	Team        Type = "team"
	Record      Type = "record"
	References  Type = "references"
	File        Type = "file"
	Image       Type = "image"
	Document    Type = "document"

	Formula = "formula"
)

type Column string

const (
	TextColumn     Column = "value_text"
	LongTextColumn Column = "value_long_text"
	NumberColumn   Column = "value_number"
	DateColumn     Column = "value_date"
	MomentColumn   Column = "value_datetime"
	BoolColumn     Column = "value_bool"
	OptionColumn   Column = "value_option_id"
	OptionsColumn  Column = "option_id"
)

var columns = map[Type]Column{
	Text: TextColumn, URL: TextColumn, Email: TextColumn, Phone: TextColumn, User: TextColumn,
	Team: TextColumn, Record: TextColumn, File: TextColumn, Image: TextColumn,
	LongText: LongTextColumn, Document: LongTextColumn,
	Number: NumberColumn, Currency: NumberColumn,
	Date: DateColumn, DateTime: MomentColumn, Checkbox: BoolColumn,
	Select: OptionColumn, MultiSelect: OptionsColumn, References: OptionsColumn,
}

var Types = []Type{
	Text, LongText, Number, Currency, Date, DateTime, Select, MultiSelect, Checkbox, URL,
	Email, Phone, User, Team, Record, References, File, Image, Document,
}

func (t Type) Known() bool { return columns[t] != "" }

func (t Type) Column() Column { return columns[t] }

func (t Type) Among(kinds ...Type) bool { return slices.Contains(kinds, t) }

func (t Type) HasOptions() bool { return t.Among(Select, MultiSelect) }

func (t Type) Textual() bool { return t.Among(Text, LongText, URL, Email, Phone) }

func (t Type) Unique() bool { return t.Among(Text, Number, URL, Email, Phone) }

func (t Type) Sortable() bool {
	return !t.Among(MultiSelect, LongText, User, Team, Record, References, File, Image, Document)
}

func (t Type) IsFile() bool { return t.Among(File, Image) }

func (t Type) HoldsFiles() bool { return t.Among(File, Image, Document) }

func (t Type) Becomes(target Type) bool {
	texts, numbers := []Type{Text, URL, Email, Phone}, []Type{Number, Currency}
	return t == target || t.Among(texts...) && target.Among(texts...) || t.Among(numbers...) && target.Among(numbers...)
}

func ResultType(name string) (Type, bool) {
	if name == "boolean" {
		return Checkbox, true
	}
	return Type(name), Type(name).Among(Number, Currency, Date, Text)
}

func resultName(kind Type) string {
	if kind == Checkbox {
		return "boolean"
	}
	return string(kind)
}

func Identifier(text string, longest int) bool {
	if len(text) == 0 || len(text) > longest || text[0] < 'a' || text[0] > 'z' || text[len(text)-1] == '_' {
		return false
	}
	for index := range len(text) {
		letter := text[index]
		if letter == '_' && text[index-1] == '_' || letter != '_' && (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9') {
			return false
		}
	}
	return true
}
