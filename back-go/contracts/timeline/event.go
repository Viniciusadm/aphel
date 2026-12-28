package timeline

import "encoding/json"

type Performer struct {
	Kind string  `json:"kind"`
	ID   *string `json:"id"`
}

type EventMetadata struct {
	EventID    string          `json:"event_id"`
	Type       string          `json:"event_type"`
	RecordType string          `json:"record_type"`
	RecordID   string          `json:"record_id"`
	Payload    json.RawMessage `json:"payload"`
	Actor      Performer       `json:"service_actor"`
	Automation *Automation     `json:"automation,omitempty"`
	Email      any             `json:"email,omitempty"`
}

type Automation struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
