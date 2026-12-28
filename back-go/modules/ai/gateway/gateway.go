package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/shopspring/decimal"
)

const (
	CodeNotConfigured = "ai_not_configured"
	CodeDisabled      = "ai_task_disabled"
	codeUnknownTask   = "ai_unknown_task"
	codeFile          = "ai_file_unsupported"
	noAnswer          = "no AI model answered"
	mostFileBytes     = 20 << 20
)

type Gateway struct {
	Inform func(ctx context.Context, options *ai.Options, request *ai.Request)
}

type candidate struct {
	profile *Profile
	model   *Model
}

func (c *candidate) cost(usage *ai.Usage) *Cost {
	var sum decimal.Decimal
	known := false
	for _, part := range []*decimal.Decimal{
		costOf(usage.InputTokens, c.model.InputPrice, million), costOf(usage.OutputTokens, c.model.OutputPrice, million),
		costOf(usage.AudioSeconds, c.model.AudioPrice, minute),
	} {
		if part != nil {
			sum, known = sum.Add(*part), true
		}
	}
	if !known {
		return nil
	}
	cost := costText(sum.RoundBank(6))
	return &cost
}

func (c *candidate) endpoint(ctx context.Context) (*endpoint, error) {
	return endpointOf(ctx, c.profile, c.model)
}

func endpointOf(ctx context.Context, profile *Profile, model *Model) (*endpoint, error) {
	key, err := revealKey(ctx, profile)
	return &endpoint{protocol: profile.Protocol, address: profile.Address, key: key, model: model.Model, structured: model.supports(ai.Structures)}, err
}

func taskOf(ctx context.Context, key string) (*ai.Task, error) {
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return nil, err
	}
	for index := range tasks {
		if tasks[index].Key == key {
			return &tasks[index], nil
		}
	}
	return nil, fault.New(fault.Validation, codeUnknownTask, key+" is not a known AI task")
}

type catalog struct {
	routes   routing
	profiles []Profile
}

func readCatalog(ctx context.Context) (*catalog, error) {
	known, err := routes(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := Profiles(ctx)
	return &catalog{known, profiles}, err
}

func (c *catalog) find(id string) *candidate {
	for index := range c.profiles {
		profile := &c.profiles[index]
		if !profile.Active {
			continue
		}
		if model := profile.model(func(model *Model) bool { return model.ID == id }); model != nil {
			return &candidate{profile, model}
		}
	}
	return nil
}

func (c *catalog) candidates(task *ai.Task, tier *ai.Tier, needs ...ai.Capability) ([]candidate, error) {
	if !c.routes.enabled(task.Key) {
		return nil, fault.New(fault.Forbidden, CodeDisabled, "the AI task "+task.Key+" is turned off")
	}
	var found []candidate
	for _, id := range c.routes.modelsFor(task, tier) {
		if known := c.find(id); known != nil && known.model.serves(needs) {
			found = append(found, *known)
		}
	}
	if found != nil {
		return found, nil
	}
	if tier == nil {
		tier = &task.Tier
	}
	return nil, unavailable(CodeNotConfigured, fmt.Sprintf("no active AI model is routed for %s (%s); set it up in AI providers and routing", task.Key, *tier))
}

func candidatesFor(ctx context.Context, options *ai.Options, needs ...ai.Capability) ([]candidate, error) {
	task, err := taskOf(ctx, options.Task)
	if err != nil {
		return nil, err
	}
	known, err := readCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return known.candidates(task, options.Tier, needs...)
}

type attempt struct {
	options   *ai.Options
	candidate *candidate
	number    int
	started   time.Time
}

func (a *attempt) record(ctx context.Context, failure error, usage *ai.Usage) (*call, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	actor := actorOf(scope)
	made := &call{
		ID: clock.NewID(), User: &actor, Task: a.options.Task, Profile: &a.candidate.profile.ID, Provider: a.candidate.profile.Name, Model: a.candidate.model.Model,
		Status: "success", Milliseconds: min(time.Since(a.started).Milliseconds(), math.MaxUint32), Attempt: min(a.number, math.MaxUint8), Created: clock.Moment{Time: clock.Now()},
	}
	if a.options.Record != nil {
		subject := *a.options.Record
		made.RecordType, made.RecordID = &subject.Type, &subject.ID
	}
	if a.options.Correlation != "" {
		correlation := a.options.Correlation
		made.Correlation = &correlation
	}
	if failure != nil {
		code := codeOf(failure)
		made.Status, made.Error = "error", &code
	} else {
		made.InputTokens, made.OutputTokens, made.AudioSeconds, made.Cost = usage.InputTokens, usage.OutputTokens, usage.AudioSeconds, a.candidate.cost(usage)
	}
	return made, keepCall(ctx, made)
}

func codeOf(err error) string {
	known := fault.From(err)
	switch {
	case known.Code != "":
		return known.Code
	case known.Kind == fault.Configuration:
		return "configuration_error"
	case known.Kind == fault.Validation:
		return "validation_error"
	case known.Kind == fault.RateLimited:
		return "rate_limited"
	}
	return "internal_error"
}

func each[T any](ctx context.Context, options *ai.Options, candidates []candidate, run func(at *endpoint) (T, ai.Usage, error), kept func(made *call, answer T, failure error) error, again func(error) bool) (answer T, made *call, chosen *candidate, err error) {
	last := error(unavailable(CodeNotConfigured, noAnswer))
	for index := range candidates {
		tried := attempt{options, &candidates[index], index + 1, time.Now()}
		at, err := candidates[index].endpoint(ctx)
		if err != nil {
			return answer, nil, nil, err
		}
		answer, usage, failure := run(at)
		made, err := tried.record(ctx, failure, &usage)
		if err == nil && kept != nil {
			err = kept(made, answer, failure)
		}
		switch {
		case err != nil:
			return answer, nil, nil, err
		case failure == nil:
			return answer, made, tried.candidate, nil
		case !again(failure):
			return answer, nil, nil, failure
		}
		slog.WarnContext(ctx, "AI attempt failed, trying the next routed model", "task", options.Task, "model", made.Model, "error", failure)
		last = failure
	}
	return answer, nil, nil, last
}

func needsOf(request *ai.Request) []ai.Capability {
	needs := []ai.Capability{ai.Chats}
	if len(request.Tools) > 0 {
		needs = append(needs, ai.UsesTools)
	}
	if slices.ContainsFunc(request.Messages, func(message ai.Message) bool { return message.HasFiles() }) {
		needs = append(needs, ai.ReadsFiles)
	}
	return needs
}

func checkFiles(request *ai.Request) error {
	total := 0
	for _, message := range request.Messages {
		for _, content := range message.Content {
			if content.Kind != ai.File {
				continue
			}
			if !slices.Contains(ai.FileTypes, content.MediaType) {
				return fault.New(fault.Validation, codeFile, content.MediaType+" files cannot be sent to AI; use PDF, PNG, JPEG, WebP or GIF")
			}
			total += len(content.Data) / 4 * 3
		}
	}
	if total > mostFileBytes {
		return fault.New(fault.Validation, codeFile, "the files of one AI request must add up to at most 20 MB")
	}
	return nil
}

func checkOutput(request *ai.Request, response *ai.Response) error {
	if request.Output == nil {
		return nil
	}
	if response.Output == nil {
		return unavailable(CodeInvalid, "the AI answer was not the expected JSON")
	}
	written, err := payload.Encode(request.Output.Schema)
	if err != nil {
		return err
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(written))
	if err != nil {
		return err
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("answer.json", document); err != nil {
		return fault.New(fault.Validation, "", "the output schema is not valid JSON Schema: "+err.Error())
	}
	schema, err := compiler.Compile("answer.json")
	if err != nil {
		return fault.New(fault.Validation, "", "the output schema is not valid JSON Schema: "+err.Error())
	}
	answer, err := jsonschema.UnmarshalJSON(bytes.NewReader(response.Output))
	if err != nil {
		return unavailable(CodeInvalid, "the AI answer was not the expected JSON")
	}
	if err := schema.Validate(answer); err != nil {
		return unavailable(CodeInvalid, "the AI answer did not follow the expected format: "+refusalOf(err))
	}
	return nil
}

func refusalOf(err error) string {
	var refused *jsonschema.ValidationError
	if !errors.As(err, &refused) {
		return err.Error()
	}
	for len(refused.Causes) > 0 {
		refused = refused.Causes[0]
	}
	lines := strings.Split(strings.TrimSpace(refused.Error()), "\n")
	return strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "- ")
}

func logged(request *ai.Request) map[string]any {
	messages := make([]ai.Message, len(request.Messages))
	copy(messages, request.Messages)
	shown := map[string]any{"system": request.System, "messages": messages, "max_tokens": request.MaxTokens, "temperature": request.Temperature, "tools": request.Tools, "output": request.Output}
	if request.Tools == nil {
		shown["tools"] = []ai.Tool{}
	}
	if request.Temperature != nil {
		shown["temperature"] = float64(*request.Temperature)
	}
	return shown
}

func withoutFiles(request *ai.Request) map[string]any {
	trimmed := *request
	trimmed.Messages = slices.Clone(request.Messages)
	for index := range trimmed.Messages {
		contents := slices.Clone(trimmed.Messages[index].Content)
		for part := range contents {
			if contents[part].Kind == ai.File {
				contents[part].Data = fmt.Sprintf("[%d bytes not kept]", len(contents[part].Data)/4*3)
			}
		}
		trimmed.Messages[index].Content = contents
	}
	return logged(&trimmed)
}

func (g *Gateway) Complete(ctx context.Context, options ai.Options, request ai.Request) (*ai.Outcome, error) {
	settings, err := SettingsOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkFiles(&request); err != nil {
		return nil, err
	}
	candidates, err := candidatesFor(ctx, &options, needsOf(&request)...)
	if err != nil {
		return nil, err
	}
	if err := reserve(ctx, settings); err != nil {
		return nil, err
	}
	if g.Inform != nil {
		g.Inform(ctx, &options, &request)
	}
	answer, made, chosen, err := each(ctx, &options, candidates, func(at *endpoint) (*ai.Response, ai.Usage, error) {
		response, err := at.complete(ctx, &request)
		if err == nil {
			err = checkOutput(&request, response)
		}
		if err != nil {
			return nil, ai.Usage{}, err
		}
		return response, response.Usage, nil
	}, func(made *call, answer *ai.Response, failure error) error {
		if settings.Kept == 0 {
			return nil
		}
		var response any
		if failure == nil {
			response = answer
		}
		return keepPayload(ctx, made.ID, withoutFiles(&request), response, settings.Kept)
	}, func(err error) bool { return retryable(err) || fault.Is(err, CodeInvalid) })
	if err != nil {
		return nil, err
	}
	return &ai.Outcome{CallID: made.ID, Response: *answer, Provider: chosen.profile.Name, Model: chosen.model.Model, CostUSD: (*string)(made.Cost)}, nil
}

func at(options *ai.Options, tier ai.Tier) {
	if options.Tier == nil {
		options.Tier = &tier
	}
}

func (g *Gateway) Embed(ctx context.Context, options ai.Options, texts []string) (*ai.Embeddings, error) {
	at(&options, ai.Embedding)
	settings, err := SettingsOf(ctx)
	if err != nil {
		return nil, err
	}
	candidates, err := candidatesFor(ctx, &options, ai.Embeds)
	if err != nil {
		return nil, err
	}
	if err := reserve(ctx, settings); err != nil {
		return nil, err
	}
	vectors, made, chosen, err := each(ctx, &options, candidates, func(at *endpoint) ([][]float32, ai.Usage, error) {
		return at.speaks().embed(ctx, at, texts)
	}, nil, retryable)
	if err != nil {
		return nil, err
	}
	return &ai.Embeddings{CallID: made.ID, Vectors: vectors, Model: chosen.model.Model}, nil
}

func (g *Gateway) Transcribe(ctx context.Context, options ai.Options, audio ai.Audio) (*ai.Transcript, error) {
	at(&options, ai.Transcription)
	settings, err := SettingsOf(ctx)
	if err != nil {
		return nil, err
	}
	candidates, err := candidatesFor(ctx, &options, ai.Transcribes)
	if err != nil {
		return nil, err
	}
	if err := reserve(ctx, settings); err != nil {
		return nil, err
	}
	written, made, chosen, err := each(ctx, &options, candidates, func(at *endpoint) (string, ai.Usage, error) {
		heard, usage, err := at.speaks().transcribe(ctx, at, &audio)
		if err == nil && strings.TrimSpace(heard) == "" {
			err = unavailable(codeEmpty, "the transcription came back empty")
		}
		return heard, usage, err
	}, nil, retryable)
	if err != nil {
		return nil, err
	}
	return &ai.Transcript{CallID: made.ID, Text: written, Model: chosen.model.Model}, nil
}

func (g *Gateway) Routed(ctx context.Context, key string) (bool, error) {
	task, err := taskOf(ctx, key)
	if err != nil {
		return false, err
	}
	known, err := readCatalog(ctx)
	if err != nil {
		return false, err
	}
	return known.routed(task), nil
}

func (c *catalog) routed(task *ai.Task) bool {
	_, err := c.candidates(task, nil, task.Tier.Needs())
	return err == nil
}

func JSONOf(response *ai.Response) json.RawMessage {
	if response.Output != nil {
		return response.Output
	}
	return ObjectIn(response.Text)
}
