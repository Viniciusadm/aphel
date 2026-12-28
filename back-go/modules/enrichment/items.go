package enrichment

import (
	"slices"
	"strings"

	"aphel/module"
	"aphel/record"
)

const (
	cnpjField   = "tax_id"
	cnpjItem    = "cnpj"
	cnpjLabel   = "CNPJ"
	addressItem = "address"
	automatic   = "automatic"
)

type dataItem struct {
	key     string
	label   string
	target  string
	accepts []string
}

func (i dataItem) setting() string { return "field_" + i.key }

func text(key, label, target string, more ...string) dataItem {
	return dataItem{key, label, target, append(more, "text")}
}

var dataItems = []dataItem{
	text("legal_name", "Razão social", ""),
	text("trade_name", "Nome fantasia", ""),
	{"activity", "Atividade principal (CNAE)", "industry", []string{"text", "long_text"}},
	text("size", "Porte", ""),
	text("registration_status", "Situação cadastral", ""),
	text("opened_on", "Data de abertura", "", "date"),
	{addressItem, "Endereço completo", "", []string{"text", "long_text"}},
	text("address_street", "Logradouro", "address_street"),
	text("address_number", "Número", "address_number"),
	text("address_complement", "Complemento", "address_complement"),
	text("address_district", "Bairro", "address_district"),
	text("address_city", "Cidade", "address_city"),
	text("address_state", "Estado (UF)", "address_state"),
	text("address_postal_code", "CEP", "address_postal_code"),
	text("phone", "Telefone", "phone", "phone"),
	text("email", "E-mail", "email", "email"),
}

func settings() []module.Setting {
	declared := []module.Setting{{
		Key: automatic, Label: "Permitir enriquecimento automático", Kind: module.Boolean, Default: false,
		Help: "Só com esta opção ligada a ação de automação \"Enriquecer empresa pelo CNPJ\" preenche campos sem clique",
	}}
	for _, item := range dataItems {
		setting := module.Setting{
			Key: item.setting(), Label: item.label, Kind: module.Field, RecordType: company, FieldTypes: item.accepts,
			Help: "Campo da empresa que recebe este dado; vazio = não preencher",
		}
		if item.target != "" {
			setting.Default = item.target
		}
		declared = append(declared, setting)
	}
	return declared
}

type target struct {
	item, label, field string
}

func targets(chosen module.Settings) []target {
	mapped, used := []target{{cnpjItem, cnpjLabel, cnpjField}}, []string{cnpjField}
	for _, item := range dataItems {
		field := chosen.Text(item.setting())
		if slices.Contains(used, field) {
			field = ""
		}
		mapped, used = append(mapped, target{item.key, item.label, field}), append(used, field)
	}
	return mapped
}

func itemKeys() []string {
	keys := []string{cnpjItem}
	for _, item := range dataItems {
		keys = append(keys, item.key)
	}
	return keys
}

func currentValue(company record.Values, key string) any {
	if value := company[key]; value != nil {
		return value
	}
	custom, _ := company["custom_fields"].(record.Values)
	return custom[key]
}

func formatCNPJ(digits string) string {
	if len(digits) != 14 {
		return digits
	}
	return digits[:2] + "." + digits[2:5] + "." + digits[5:8] + "/" + digits[8:12] + "-" + digits[12:]
}

func joined(separator string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), separator)
}

func fullAddress(data map[string]string) string {
	return joined(" - ",
		joined(", ", data["address_street"], data["address_number"]), data["address_complement"], data["address_district"],
		joined("/", data["address_city"], data["address_state"]), data["address_postal_code"])
}
