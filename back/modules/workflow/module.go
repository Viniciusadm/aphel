package workflow

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/configuration"
	contract "aphel/contracts/workflow"
	"aphel/field"
	"aphel/module"
	"aphel/objects/settings"
	"aphel/outbox"
	"aphel/query"
	"aphel/record"
)

var checklistResource = change.PublicResource{Key: "workflow.record", Payload: true}

var Module = module.Module{
	Key:         contract.Key,
	Name:        "Workflow",
	Description: "Workflow stages (probability, rotting, required fields, guidance and checklist) and lost reasons",
	Tables: []string{
		"lost_reasons", "workflow", "workflow_stage_checklist_items", "workflow_stage_guidance", "workflow_stages", "workflow_teams", "workflow_checklist_progress",
	},
	Permissions: []access.Definition{{Permission: canRead, Roles: []string{"admin", "manager", "member"}}},
	Entities: []*record.Entity{
		catalogued(contract.Pipelines, "workflow", field.Localized("Funnels", "Funis"), field.Localized("Funnel", "Funil")),
		catalogued(contract.Stages, "workflow_stages", field.Localized("Stages", "Etapas"), field.Localized("Stage", "Etapa")),
		catalogued(contract.LostReason, "lost_reasons", field.Localized("Lost reasons", "Motivos de perda"), field.Localized("Lost reason", "Motivo de perda")),
	},
	Extends:   []record.Addition{stagnation},
	Contracts: []module.Contract{contract.Contract},
	Consumers: []outbox.Consumer{defaults},
	Routes:    routes,
	Public: []change.PublicEvent{
		{Type: itemChecked, Resource: checklistResource, Description: "An item of the stage checklist of the record was checked"},
		{Type: itemUnchecked, Resource: checklistResource, Description: "An item of the stage checklist of the record was unchecked"},
	},
	Extensions: append([]any{
		catalog{}, requirements, guidanceHooks, forgetting, settings.TypedTable("workflow_checklist_progress"),
		pipelinesSection, reasonsSection, guidanceSection, listPipelinesOperation,
		&module.Reference{Kind: contract.Stages, Exists: func(ctx context.Context, id string) (bool, error) {
			_, err := showStage(ctx, id)
			return module.Exists(err)
		}},
		&configuration.FragmentLayout{Section: reasonsKey, Collections: []configuration.FragmentCollection{{Kind: reasonItem, Fields: []string{"key"}}}},
		&configuration.FragmentLayout{Section: contract.Section, Nested: &configuration.NestedFragments{Parent: pipelineItem, Child: stageItem, Children: "stages"}},
		query.LookupTitle{Type: contract.Pipelines, Table: "workflow", Column: "name"},
		query.LookupTitle{Type: contract.Stages, Table: "workflow_stages", Column: "name"},
		query.LookupTitle{Type: contract.LostReason, Table: "lost_reasons", Column: "name"},
	}, references...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create workflow", File: "0001_create_pipelines.sql"},
		{Version: 2, Description: "pipelines per record type", File: "0002_pipelines_per_record_type.sql"},
	},
}

func catalogued(kind, table string, plural, singular field.Labels) *record.Entity {
	return &record.Entity{
		Type: kind, Table: table, Read: canRead, Title: "name",
		Traits: record.Traits{record.Global: nil, record.PluralLabels: plural, record.SingularLabels: singular},
		Fields: append([]record.Field{
			{Key: "name", Labels: field.Localized("Name", "Nome"), Type: field.Text},
			{Key: "is_active", Labels: field.Localized("Active", "Ativo"), Type: field.Checkbox},
		}, record.Timestamps()...),
	}
}

type pipelineFilter struct {
	RecordType string `json:"record_type,default"`
}

type pipelineList struct {
	Data []contract.PipelineView `json:"data"`
}

var listPipelinesOperation = module.Handle(module.Operation[pipelineFilter, pipelineList]{Key: "workflow.list"}, module.Spec{
	Description: "Pipelines of a record type visible to the actor, with their stages: { record_type } -> { data }",
	Effect:      module.Reads,
}, func(ctx context.Context, input pipelineFilter) (pipelineList, error) {
	found, err := listPipelines(ctx, input.RecordType)
	return pipelineList{found}, err
})

type catalog struct{}

var _ contract.Catalog = catalog{}

func (catalog) Pipelines(ctx context.Context, recordType string) ([]contract.Pipeline, error) {
	return pipelinesOf(ctx, recordType)
}

func (catalog) Pipeline(ctx context.Context, id string) (*contract.Pipeline, error) {
	return pipelineByID(ctx, id)
}

func (catalog) DefaultPipeline(ctx context.Context, recordType string) (*contract.Pipeline, error) {
	return defaultPipeline(ctx, recordType)
}

func (catalog) Stages(ctx context.Context, pipelineIDs ...string) ([]contract.PipelineStage, error) {
	return stagesOf(ctx, pipelineIDs...)
}

func (catalog) Stage(ctx context.Context, id string) (*contract.PipelineStage, error) {
	return stageByID(ctx, id)
}

func (catalog) StageNames(ctx context.Context, ids []string) (map[string]string, error) {
	return stageNames(ctx, ids)
}

func (catalog) LostReasons(ctx context.Context) ([]contract.Reason, error) { return allReasons(ctx) }

func (catalog) LostReason(ctx context.Context, id string) (*contract.Reason, error) {
	return reasonByID(ctx, id)
}

func (catalog) Views(ctx context.Context, recordType string) ([]contract.PipelineView, error) {
	return listPipelines(ctx, recordType)
}
