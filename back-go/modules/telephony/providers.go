package telephony

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/contracts/people"
	"aphel/contracts/tasks"
	"aphel/contracts/telephony"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	directory "aphel/party"
	"aphel/payload"
	"aphel/record"
)

const (
	codeProviderMissing  = "telephony_provider_not_found"
	codeRecordingMissing = "call_recording_not_found"
)

type providerView struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type startRequest struct {
	_          payload.Strict
	Provider   string  `json:"provider"`
	Phone      string  `json:"phone_number"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
}

type startedCall struct {
	Provider string `json:"provider"`
	CallID   string `json:"provider_call_id"`
}

type recordingView struct {
	URL       string  `json:"url"`
	ExpiresAt *string `json:"expires_at"`
}

type eventRequest struct {
	_            payload.Strict
	Provider     string     `json:"provider"`
	CallID       string     `json:"provider_call_id"`
	Direction    *direction `json:"direction"`
	Phone        *string    `json:"phone_number"`
	OutcomeKey   *string    `json:"outcome_key"`
	Duration     *int64     `json:"duration_seconds"`
	RecordingURL *string    `json:"recording_url"`
	FileID       *string    `json:"recording_file_id"`
	RecordType   *string    `json:"record_type"`
	RecordID     *string    `json:"record_id"`
	OccurredAt   *string    `json:"occurred_at"`
}

func available(ctx context.Context) ([]*telephony.Provider, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	contributed, err := module.Extensions[*telephony.Provider](ctx)
	if err != nil {
		return nil, err
	}
	var found []*telephony.Provider
	for _, provider := range contributed {
		if provider.Module != "" && !slices.Contains(scope.Modules, provider.Module) {
			continue
		}
		found = slices.DeleteFunc(found, func(known *telephony.Provider) bool { return known.Key == provider.Key })
		found = append(found, provider)
	}
	return found, nil
}

func findProvider(ctx context.Context, wanted string) (*telephony.Provider, error) {
	known, err := available(ctx)
	if err != nil {
		return nil, err
	}
	place := slices.IndexFunc(known, func(provider *telephony.Provider) bool { return provider.Key == wanted })
	if place < 0 {
		return nil, nil
	}
	return known[place], nil
}

func providerMissing() error {
	return fault.New(fault.NotFound, codeProviderMissing, "telephony provider is not available")
}

func listProviders(ctx context.Context) ([]providerView, error) {
	if err := access.Require(ctx, crm.ReadTasks); err != nil {
		return nil, err
	}
	known, err := available(ctx)
	views := make([]providerView, len(known))
	for index, provider := range known {
		views[index] = providerView{provider.Key, provider.Label}
	}
	return views, err
}

func (r *startRequest) subject(ctx context.Context, problems *fault.Problems) (*change.Ref, error) {
	switch {
	case r.RecordType == nil && r.RecordID == nil:
		return nil, nil
	case r.RecordType == nil || r.RecordID == nil:
		problems.Check("record_id", "record_type and record_id must be sent together")
		return nil, nil
	}
	subject, failure := files.ParseRecord(*r.RecordType, *r.RecordID)
	if failure == nil {
		readable, err := files.CanRead(ctx, subject)
		if err != nil {
			return nil, err
		}
		if readable {
			return &subject, nil
		}
	}
	problems.Check("record_id", "record was not found")
	return nil, nil
}

func startCall(ctx context.Context, request startRequest) (*startedCall, error) {
	if err := access.Require(ctx, crm.CreateTasks); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := findProvider(ctx, strings.TrimSpace(request.Provider))
	if err == nil && provider == nil {
		err = providerMissing()
	}
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	phone := tidied(&request.Phone, phoneField, longestPhone, &problems)
	subject, err := request.subject(ctx, &problems)
	if err != nil {
		return nil, err
	}
	if phone == nil && len(problems) == 0 {
		problems.Check(phoneField, "is required")
	}
	if err := problems.Failure("invalid call"); err != nil {
		return nil, err
	}
	id, err := provider.Start(ctx, telephony.StartRequest{UserID: scope.UserID, To: *phone, Record: subject})
	if err != nil {
		return nil, err
	}
	return &startedCall{provider.Key, id}, nil
}

func (c *call) provided(ctx context.Context) (*telephony.Recording, error) {
	if c.Provider == nil || c.CallID == nil {
		return nil, nil
	}
	provider, err := findProvider(ctx, *c.Provider)
	if err != nil || provider == nil || provider.Recording == nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return provider.Recording(ctx, telephony.RecordingRequest{UserID: scope.UserID, CallID: *c.CallID})
}

func recordingOf(ctx context.Context, written string) (*recordingView, error) {
	transactions, err := tasks.FindTransactions(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := transactions.Linked(ctx, written); err != nil {
		return nil, err
	}
	id, _ := clock.ParseID(written)
	found, err := findCall(ctx, id)
	if err == nil && found == nil {
		err = callMissing()
	}
	if err != nil {
		return nil, err
	}
	recording, err := found.provided(ctx)
	switch {
	case err != nil:
		return nil, err
	case recording != nil:
		return &recordingView{recording.URL, clock.OptionalText(recording.ExpiresAt)}, nil
	case found.RecordingURL != nil:
		return &recordingView{URL: *found.RecordingURL}, nil
	}
	return nil, fault.New(fault.NotFound, codeRecordingMissing, "the call has no recording")
}

func (r *eventRequest) identify(ctx context.Context) (provider, callID string, err error) {
	var problems fault.Problems
	known, id := tidied(&r.Provider, providerField, longestProvider, &problems), tidied(&r.CallID, callIDField, longestCallID, &problems)
	if known == nil && !problems.On(providerField) {
		problems.Check(providerField, "is required")
	}
	if id == nil && !problems.On(callIDField) {
		problems.Check(callIDField, "is required")
	}
	if err := problems.Failure("invalid call"); err != nil {
		return "", "", err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return "", "", err
	}
	if !ownedBy(scope.Plugin(), *known) {
		found, err := findProvider(ctx, *known)
		if err == nil && found == nil {
			err = providerMissing()
		}
		if err != nil {
			return "", "", err
		}
	}
	return *known, *id, nil
}

func ownedBy(plugin, provider string) bool {
	return plugin != "" && (provider == plugin || strings.HasPrefix(provider, plugin+"."))
}

func (r *eventRequest) changes() *updateRequest {
	return &updateRequest{
		Direction: r.Direction, OutcomeKey: r.OutcomeKey, Duration: payload.Optional[int64]{Set: r.Duration != nil, Value: r.Duration},
		Phone: given(r.Phone), RecordingURL: given(r.RecordingURL), FileID: given(r.FileID),
	}
}

func given(written *string) payload.Optional[string] {
	return payload.Optional[string]{Set: written != nil, Value: written}
}

func recordEvent(ctx context.Context, request *eventRequest) (record.Values, error) {
	if err := access.Require(ctx, crm.CreateTasks); err != nil {
		return nil, err
	}
	provider, callID, err := request.identify(ctx)
	if err != nil {
		return nil, err
	}
	known, err := callOfProvider(ctx, provider, callID)
	if err != nil {
		return nil, err
	}
	if known != "" {
		return revise(ctx, known, request.changes(), nil)
	}
	written := &logRequest{
		RecordType: request.RecordType, RecordID: request.RecordID, Direction: request.Direction, Duration: request.Duration, Phone: request.Phone,
		RecordingURL: request.RecordingURL, FileID: request.FileID, OccurredAt: request.OccurredAt, Provider: &provider, CallID: &callID,
	}
	if request.OutcomeKey != nil {
		written.OutcomeKey = *request.OutcomeKey
	}
	if request.RecordType == nil && request.RecordID == nil {
		caller, err := callerOf(ctx, request.Phone)
		if err != nil {
			return nil, err
		}
		if caller != nil {
			written.RecordType, written.RecordID = &caller.Type, &caller.ID
		}
	}
	return logCall(ctx, written, true)
}

func callerOf(ctx context.Context, phone *string) (*change.Ref, error) {
	if phone == nil || strings.TrimSpace(*phone) == "" {
		return nil, nil
	}
	found, err := directory.Find(ctx, directory.Lookup{Kind: party.Phone, Values: []string{strings.TrimSpace(*phone)}})
	if err != nil || len(found) == 0 {
		return nil, err
	}
	place := slices.IndexFunc(found, func(match directory.Match) bool { return match.Record.Type == people.Record })
	return &found[max(place, 0)].Record, nil
}
