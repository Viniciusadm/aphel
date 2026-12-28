package aifields

import (
	"aphel/module"
	"aphel/payload"
)

type FillRequest struct {
	_     payload.Strict
	Type  string   `json:"record_type"`
	ID    string   `json:"record_id"`
	Text  *string  `json:"text"`
	Files []string `json:"file_ids,default"`
}

type Queued struct {
	Queued bool `json:"queued"`
}

var Fill = module.Operation[FillRequest, Queued]{Key: FillTask}
