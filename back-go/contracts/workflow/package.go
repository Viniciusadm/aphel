package workflow

import "aphel/payload"

const Section = "workflow"

type PackagePipeline struct {
	_          payload.Strict
	Key        string         `json:"key"`
	RecordType string         `json:"record_type"`
	Name       string         `json:"name"`
	Default    bool           `json:"default,default,omitempty"`
	Stages     []PackageStage `json:"stages"`
}

type PackageStage struct {
	_             payload.Strict
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Probability   int64    `json:"probability"`
	RottingDays   *int64   `json:"rotting_days,omitempty"`
	EntryRequired []string `json:"entry_required_fields,default,omitempty"`
	ExitRequired  []string `json:"exit_required_fields,default,omitempty"`
}

func StageKey(pipeline, stage string) string { return pipeline + "/" + stage }
