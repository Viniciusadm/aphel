package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/field"
	"aphel/httpapi"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
)

const (
	Use       access.Permission = "ai.use"
	ViewUsage access.Permission = "ai.view_usage"

	codeCalls    = "ai_invalid_calls_query"
	usualPage    = 25
	largestPage  = 100
	longestTask  = 100
	testedTokens = 16
)

func Routes(r *httpapi.Group) {
	r.Get("/ai/status", answering(status))
	r.Get("/ai/calls", answerCalls)
	r.Get("/ai/profiles", answering(managed(Profiles)))
	r.Post("/ai/profiles", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[profileInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createProfile(r.Context(), &input))
	})
	r.Get("/ai/provider-presets", answering(managed(presets)))
	r.Patch("/ai/profiles/{profile_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		input, err := httpapi.Body[profileInput](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateProfile(r.Context(), r.PathValue("profile_id"), &input, expected))
	})
	r.Delete("/ai/profiles/{profile_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteProfile(r.Context(), r.PathValue("profile_id")))
	})
	r.Post("/ai/profiles/{profile_id}/test", answerTest)
	r.Get("/ai/routing", answering(managed(shownRouting)))
	r.Put("/ai/routing", func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[struct {
			_      payload.Strict
			Routes []routeInput `json:"routes"`
		}](w, r)
		if err != nil {
			return err
		}
		if err := replaceRouting(r.Context(), input.Routes); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(shownRouting(r.Context()))
	})
}

func answering[T any](read func(context.Context) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(read(r.Context()))
	}
}

func managed[T any](read func(context.Context) (T, error)) func(context.Context) (T, error) {
	return func(ctx context.Context) (found T, err error) {
		if err := access.Require(ctx, access.SettingsManage); err != nil {
			return found, err
		}
		return read(ctx)
	}
}

func labelsOf(task *ai.Task) field.Labels { return field.Localized(task.LabelEN, task.LabelPT) }

type taskStatus struct {
	Key     string       `json:"key"`
	Labels  field.Labels `json:"labels"`
	Enabled bool         `json:"enabled"`
	Routed  bool         `json:"routed"`
}

type providerStatus struct {
	Name    string `json:"name"`
	Address string `json:"base_url"`
}

type statusAnswer struct {
	Configured bool             `json:"configured"`
	Providers  []providerStatus `json:"providers"`
	Daily      int              `json:"daily_limit"`
	Used       int              `json:"used_today"`
	Remaining  int              `json:"remaining_today"`
	Hourly     int              `json:"user_hourly_limit"`
	Personal   bool             `json:"send_personal_data"`
	Tasks      []taskStatus     `json:"tasks"`
}

func usage(ctx context.Context) (*Settings, int, error) {
	settings, err := SettingsOf(ctx)
	if err != nil {
		return nil, 0, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, 0, err
	}
	used, err := UsedOn(ctx, DayIn(profile))
	return settings, used, err
}

func status(ctx context.Context) (*statusAnswer, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if !scope.Has(ViewUsage) {
		if err := scope.Require(Use); err != nil {
			return nil, err
		}
	}
	known, err := readCatalog(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return nil, err
	}
	settings, used, err := usage(ctx)
	if err != nil {
		return nil, err
	}
	answer := &statusAnswer{
		Providers: []providerStatus{}, Daily: settings.Daily, Used: used, Remaining: max(settings.Daily-used, 0), Hourly: settings.Hourly, Personal: settings.Personal,
		Tasks: make([]taskStatus, len(tasks)),
	}
	for index := range tasks {
		task := &tasks[index]
		answer.Tasks[index] = taskStatus{task.Key, labelsOf(task), known.routes.enabled(task.Key), known.routed(task)}
		answer.Configured = answer.Configured || answer.Tasks[index].Routed
	}
	for _, profile := range known.profiles {
		if profile.Active {
			answer.Providers = append(answer.Providers, providerStatus{profile.Name, profile.Address})
		}
	}
	return answer, nil
}

type callsMeta struct {
	Total     int     `json:"total"`
	Page      int     `json:"page"`
	PerPage   int     `json:"per_page"`
	UsedToday int     `json:"used_today"`
	Daily     int     `json:"daily_limit"`
	Month     *Totals `json:"last_30_days"`
}

func pageNumber(written, name string, otherwise int) (int, error) {
	if written == "" {
		return otherwise, nil
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(written, "+"), 10, 32)
	if err != nil || number < 1 {
		return 0, fault.New(fault.Validation, codeCalls, name+" must be a positive integer")
	}
	return int(number), nil
}

func answerCalls(w http.ResponseWriter, r *http.Request) error {
	ctx, asked := r.Context(), r.URL.Query()
	if err := access.Require(ctx, ViewUsage); err != nil {
		return err
	}
	filter := callFilter{strings.TrimSpace(asked.Get("task")), asked.Get("status")}
	switch {
	case len([]rune(filter.task)) > longestTask:
		return fault.New(fault.Validation, codeCalls, "task is too long")
	case filter.status != "" && filter.status != "success" && filter.status != "error":
		return fault.New(fault.Validation, codeCalls, "status must be success or error")
	}
	page, err := pageNumber(asked.Get("page"), "page", 1)
	if err != nil {
		return err
	}
	size, err := pageNumber(asked.Get("per_page"), "per_page", usualPage)
	if err != nil {
		return err
	}
	size = min(size, largestPage)
	found, total, err := listCalls(ctx, filter, (page-1)*size, size)
	if err != nil {
		return err
	}
	settings, used, err := usage(ctx)
	if err != nil {
		return err
	}
	month, err := MonthTotals(ctx)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, http.StatusOK, map[string]any{"data": append([]call{}, found...), "meta": callsMeta{total, page, size, used, settings.Daily, month}})
}

type testAnswer struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func answerTest(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[struct {
		_     payload.Strict
		Model *string `json:"model_id"`
	}](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	profile, err := findProfile(ctx, r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	model := profile.model(func(model *Model) bool { return input.Model == nil || model.ID == *input.Model })
	if model == nil {
		return httpapi.Answer(w, http.StatusOK, testAnswer{Code: "no_model", Message: "add a model to this provider first"})
	}
	answer := testAnswer{OK: true, Code: "ok"}
	if answer.Message, err = testModel(ctx, profile, model); err != nil {
		answer = testAnswer{Code: codeOf(err), Message: fault.From(err).Public()}
	}
	return httpapi.Answer(w, http.StatusOK, answer)
}

func testModel(ctx context.Context, profile *Profile, model *Model) (string, error) {
	at, err := endpointOf(ctx, profile, model)
	if err != nil {
		return "", err
	}
	started := time.Now()
	switch {
	case model.supports(ai.Chats):
		_, err = at.complete(ctx, &ai.Request{System: "This is a connection check. Answer with the single word ok.", Messages: []ai.Message{ai.Says(ai.User, "ping")}, MaxTokens: testedTokens})
	case model.supports(ai.Embeds):
		_, _, err = at.speaks().embed(ctx, at, []string{"ping"})
	default:
		return model.Model + " is saved; transcription is checked on the first audio", nil
	}
	return model.Model + " answered in " + strconv.FormatInt(time.Since(started).Milliseconds(), 10) + " ms", err
}

type routeAnswer struct {
	Target  string   `json:"target"`
	Models  []string `json:"model_ids"`
	Enabled bool     `json:"enabled"`
}

type taskAnswer struct {
	Key     string       `json:"key"`
	Tier    ai.Tier      `json:"tier"`
	Labels  field.Labels `json:"labels"`
	Enabled bool         `json:"enabled"`
	Models  []string     `json:"model_ids"`
}

type routingAnswer struct {
	Tiers []routeAnswer `json:"tiers"`
	Tasks []taskAnswer  `json:"tasks"`
}

func shownRouting(ctx context.Context) (*routingAnswer, error) {
	known, err := routes(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return nil, err
	}
	models := func(target string) []string { return append([]string{}, known[target].Models...) }
	answer := &routingAnswer{Tasks: make([]taskAnswer, len(tasks))}
	for _, tier := range ai.Tiers {
		answer.Tiers = append(answer.Tiers, routeAnswer{tierTarget(tier), models(tierTarget(tier)), true})
	}
	for index := range tasks {
		task := &tasks[index]
		answer.Tasks[index] = taskAnswer{task.Key, task.Tier, labelsOf(task), known.enabled(task.Key), models(taskTarget(task.Key))}
	}
	slices.SortFunc(answer.Tasks, func(left, right taskAnswer) int { return cmp.Compare(left.Key, right.Key) })
	return answer, nil
}

type preset struct {
	Key      string            `json:"key"`
	Name     string            `json:"name"`
	Label    map[string]string `json:"label"`
	Protocol string            `json:"protocol"`
	Address  string            `json:"base_url"`
	KeyURL   *string           `json:"key_url"`
	Keyed    bool              `json:"requires_key"`
	Models   []presetModel     `json:"models"`
	Plugin   *string           `json:"plugin"`
}

type presetModel struct {
	ID *string `json:"id"`
	modelInput
}

func presetOf(offered *module.Contribution) *preset {
	var data map[string]json.RawMessage
	_ = json.Unmarshal(offered.Data, &data)
	written := func(key string) string {
		var text string
		_ = json.Unmarshal(data[key], &text)
		return strings.TrimSpace(text)
	}
	found := &preset{Key: offered.Name, Name: offered.Title, Label: map[string]string{}, Protocol: written("protocol"), Address: written("base_url"), Keyed: true, Models: []presetModel{}}
	switch found.Protocol {
	case Anthropic, OpenAI:
	case "plugin", "":
		if found.Protocol = pluginPrefix + offered.Name; !validProtocol(found.Protocol) {
			return nil
		}
	default:
		return nil
	}
	found.Address = cmp.Or(found.Address, usualAddress(found.Protocol))
	if payload.Decode(data["label"], &found.Label) != nil {
		found.Label = map[string]string{}
	}
	var models []modelInput
	if payload.Decode(data["models"], &models) == nil {
		for _, model := range models {
			found.Models = append(found.Models, presetModel{modelInput: model})
		}
	}
	found.Name = cmp.Or(found.Name, found.Label["pt-BR"], offered.Name)
	if address := written("key_url"); strings.HasPrefix(address, "https://") {
		found.KeyURL = &address
	}
	var keyed bool
	if json.Unmarshal(data["requires_key"], &keyed) == nil {
		found.Keyed = keyed
	}
	if offered.Source != "" {
		found.Plugin = &offered.Source
	}
	return found
}

func presets(ctx context.Context) ([]preset, error) {
	offered, err := module.Contributions(ctx, providerPoint)
	if err != nil {
		return nil, err
	}
	found := []preset{}
	for index := range offered {
		if known := presetOf(&offered[index]); known != nil {
			found = append(found, *known)
		}
	}
	slices.SortStableFunc(found, func(left, right preset) int { return cmp.Compare(left.Name, right.Name) })
	return found, nil
}
