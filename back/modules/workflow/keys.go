package workflow

import (
	"context"

	"aphel/contracts/configuration"
	contract "aphel/contracts/workflow"
)

type keyedPipeline struct {
	*contract.Pipeline
	configuration.Keyed
	stages []keyedStage
}

type keyedStage struct {
	*contract.PipelineStage
	configuration.Keyed
}

func assigned[T any](ctx context.Context, kind string, items []T, named func(*T) configuration.Named) ([]configuration.Keyed, error) {
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := keys.Keys(ctx, kind)
	if err != nil {
		return nil, err
	}
	names := make([]configuration.Named, len(items))
	for index := range items {
		names[index] = named(&items[index])
	}
	return configuration.AssignKeys(names, stored), nil
}

func keyedPipelines(ctx context.Context) ([]keyedPipeline, error) {
	known, err := allPipelines(ctx)
	if err != nil {
		return nil, err
	}
	keyed, err := assigned(ctx, contract.Pipelines, known, func(pipeline *contract.Pipeline) configuration.Named {
		return configuration.Named{ID: pipeline.ID, Name: pipeline.Name}
	})
	if err != nil {
		return nil, err
	}
	pipelines := make([]keyedPipeline, len(known))
	for index := range known {
		pipelines[index] = keyedPipeline{Pipeline: &known[index], Keyed: keyed[index]}
	}
	return pipelines, nil
}

func keyedWorkflow(ctx context.Context) ([]keyedPipeline, error) {
	pipelines, err := keyedPipelines(ctx)
	if err != nil || len(pipelines) == 0 {
		return nil, err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := keys.Keys(ctx, contract.Stages)
	if err != nil {
		return nil, err
	}
	known, err := allStages(ctx)
	if err != nil {
		return nil, err
	}
	grouped := map[string][]*contract.PipelineStage{}
	for index := range known {
		grouped[known[index].PipelineID] = append(grouped[known[index].PipelineID], &known[index])
	}
	for index := range pipelines {
		pipelines[index].stages = keyStages(grouped[pipelines[index].Pipeline.ID], stored)
	}
	return pipelines, nil
}

func keyStages(known []*contract.PipelineStage, stored map[string]string) []keyedStage {
	names, own := make([]configuration.Named, len(known)), map[string]string{}
	for index, stage := range known {
		names[index] = configuration.Named{ID: stage.ID, Name: stage.Name}
		if key, written := stored[stage.ID]; written {
			own[stage.ID] = key
		}
	}
	stages := make([]keyedStage, len(known))
	for index, keyed := range configuration.AssignKeys(names, own) {
		stages[index] = keyedStage{known[index], keyed}
	}
	return stages
}

func (p *keyedPipeline) stage(key string) *keyedStage {
	return found(p.stages, func(stage *keyedStage) bool { return stage.Key == key })
}

func pipelineKeyed(pipelines []keyedPipeline, key string) *keyedPipeline {
	return found(pipelines, func(pipeline *keyedPipeline) bool { return pipeline.Key == key })
}

func keyedReasons(ctx context.Context) ([]contract.Reason, []configuration.Keyed, error) {
	known, err := allReasons(ctx)
	if err != nil {
		return nil, nil, err
	}
	keyed, err := assigned(ctx, contract.LostReason, known, func(reason *contract.Reason) configuration.Named {
		return configuration.Named{ID: reason.ID, Name: reason.Name}
	})
	return known, keyed, err
}

func packagePipelines(whole *configuration.Package) []contract.PackagePipeline {
	declared, _ := configuration.ParseSection[[]contract.PackagePipeline](whole.Section(contract.Section))
	return declared
}

func declaredPipelines(whole *configuration.Package) (keys []string) {
	for _, pipeline := range packagePipelines(whole) {
		keys = append(keys, pipeline.Key)
	}
	return keys
}

func pipelineKeys(ctx context.Context) (map[string]string, error) {
	pipelines, err := keyedPipelines(ctx)
	keys := make(map[string]string, len(pipelines))
	for index := range pipelines {
		keys[pipelines[index].Pipeline.ID] = pipelines[index].Key
	}
	return keys, err
}

var references = []any{
	&configuration.References{Kind: contract.Pipelines, PackageKeys: declaredPipelines, Keys: pipelineKeys},
	&configuration.References{Kind: contract.Stages, PackageKeys: declaredStages, Keys: stageKeys},
	&configuration.References{Kind: contract.LostReason, PackageKeys: func(*configuration.Package) []string { return nil }, Keys: reasonKeys},
	dashboardPipelines{},
}

func declaredStages(whole *configuration.Package) (keys []string) {
	for _, pipeline := range packagePipelines(whole) {
		for _, stage := range pipeline.Stages {
			keys = append(keys, contract.StageKey(pipeline.Key, stage.Key))
		}
	}
	return keys
}

func stageKeys(ctx context.Context) (map[string]string, error) {
	pipelines, err := keyedWorkflow(ctx)
	keys := map[string]string{}
	for index := range pipelines {
		for _, stage := range pipelines[index].stages {
			keys[stage.PipelineStage.ID] = contract.StageKey(pipelines[index].Key, stage.Key)
		}
	}
	return keys, err
}

func reasonKeys(ctx context.Context) (map[string]string, error) {
	_, keyed, err := keyedReasons(ctx)
	keys := make(map[string]string, len(keyed))
	for _, known := range keyed {
		keys[known.ID] = known.Key
	}
	return keys, err
}

type dashboardPipelines struct{}

func (dashboardPipelines) Kind() string { return contract.Pipelines }

func (dashboardPipelines) PackageKeys(sections map[string]any) []string {
	return declaredPipelines(&configuration.Package{Sections: sections})
}

func (dashboardPipelines) Keys(ctx context.Context) (map[string]string, error) {
	return pipelineKeys(ctx)
}
