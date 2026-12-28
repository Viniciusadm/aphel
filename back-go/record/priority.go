package record

import "aphel/field"

const (
	Low    = "low"
	Normal = "normal"
	High   = "high"
	Urgent = "urgent"
)

var Priorities = []string{Low, Normal, High, Urgent}

func PriorityField(key string, labels field.Labels) Field {
	return Field{Key: key, Labels: labels, Type: field.Select, Options: []field.Choice{
		{Value: Low, Labels: field.Localized("Low", "Baixa"), Color: "#6e7781"},
		{Value: Normal, Labels: field.Localized("Normal", "Normal"), Color: "#1f6feb"},
		{Value: High, Labels: field.Localized("High", "Alta"), Color: "#bf8700"},
		{Value: Urgent, Labels: field.Localized("Urgent", "Urgente"), Color: "#cf222e"},
	}}
}
