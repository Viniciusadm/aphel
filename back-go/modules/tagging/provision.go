package tagging

import (
	"context"
	"encoding/json"

	"aphel/contracts/provisioning"
	"aphel/fault"
	"aphel/payload"
)

type provisioned struct {
	_            payload.Strict
	Hierarchical bool   `json:"hierarchical,default"`
	Key          string `json:"key"`
	Name         string `json:"name"`
	Public       bool   `json:"public,default"`
}

func describe(vocabulary *Vocabulary) provisioned {
	return provisioned{Key: vocabulary.Key, Name: vocabulary.Name, Hierarchical: vocabulary.Hierarchical, Public: vocabulary.Public}
}

func provisionVocabulary(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	var wanted provisioned
	if err := payload.DecodeValues(request.Data, &wanted, "vocabulary"); err != nil {
		return nil, fault.Newf(fault.Validation, "plugin_pack_invalid", "%s: a vocabulary needs key and name, and optionally hierarchical and public", request.Key)
	}
	current, err := findVocabularyKey(ctx, wanted.Key)
	if err != nil {
		return nil, err
	}
	if existing := request.Existing; existing != nil {
		return reprovision(ctx, existing, current, wanted)
	}
	if current != nil {
		return outcome(provisioning.Kept, current), nil
	}
	created, err := createVocabulary(ctx, CreateVocabularyRequest{Key: wanted.Key, Name: wanted.Name, Hierarchical: wanted.Hierarchical, Public: wanted.Public})
	if err != nil {
		return nil, err
	}
	return outcome(provisioning.Created, created), nil
}

func outcome(action provisioning.Action, vocabulary *Vocabulary) *provisioning.Outcome {
	return &provisioning.Outcome{Action: action, ID: vocabulary.Key, Applied: inform(describe(vocabulary))}
}

func reprovision(ctx context.Context, existing *provisioning.Existing, current *Vocabulary, wanted provisioned) (*provisioning.Outcome, error) {
	kept := &provisioning.Outcome{Action: provisioning.UserChanged, ID: existing.ID, Applied: existing.Applied}
	if current == nil {
		kept.Action = provisioning.Removed
		return kept, nil
	}
	var applied provisioned
	if err := json.Unmarshal(existing.Applied, &applied); err != nil || applied != describe(current) {
		return kept, nil
	}
	updated, err := updateVocabulary(ctx, wanted.Key, UpdateVocabularyRequest{Name: &wanted.Name, Hierarchical: &wanted.Hierarchical, Public: &wanted.Public})
	if err != nil {
		return nil, err
	}
	return outcome(provisioning.Updated, updated), nil
}
