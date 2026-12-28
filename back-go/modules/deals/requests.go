package deals

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/deals"
	"aphel/field"
	"aphel/native"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	titleProblem  = "must have between 1 and 255 characters"
	longestSource = 140
	longestNote   = 5000
)

type status string

func (status) Choices() []string { return []string{open, won, lost} }

type request struct {
	Title         payload.Optional[string] `json:"title"`
	Amount        payload.Optional[any]    `json:"amount"`
	Currency      payload.Optional[string] `json:"currency"`
	PipelineID    payload.Optional[string] `json:"pipeline_id"`
	StageID       payload.Optional[string] `json:"stage_id"`
	Status        payload.Optional[status] `json:"status"`
	Probability   payload.Optional[any]    `json:"probability"`
	Expected      payload.Optional[string] `json:"expected_close_date"`
	ContactID     payload.Optional[string] `json:"contact_id"`
	CompanyID     payload.Optional[string] `json:"company_id"`
	OwnerID       payload.Optional[string] `json:"owner_id"`
	Source        payload.Optional[string] `json:"source"`
	LostReasonID  payload.Optional[string] `json:"lost_reason_id"`
	Note          payload.Optional[string] `json:"lost_reason_note"`
	ContractStart payload.Optional[string] `json:"contract_start"`
	ContractEnd   payload.Optional[string] `json:"contract_end"`
	Custom        record.Values            `json:"custom_fields,default"`
	Contributed   payload.Rest
}

func (r *request) Input(owner *record.Entity) *records.Input {
	input := native.InputOf(owner, r, &r.Custom, r.Contributed)
	delete(input.Values, noteField)
	return detailed(owner, input, r.Note)
}

func detailed(owner *record.Entity, input *records.Input, note payload.Optional[string]) *records.Input {
	for _, key := range []string{titleField, currencyField, pipelineField, stageField, statusField} {
		if value, given := input.Values[key]; given && value == nil {
			delete(input.Values, key)
		}
	}
	if input.Custom == nil {
		input.Custom = record.Values{}
	}
	for key, value := range input.Custom {
		if known := owner.Field(key); known != nil && known.Contributed() && known.Writable() {
			input.Values[key] = value
			delete(input.Custom, key)
		}
	}
	given := map[string]bool{noteField: note.Set}
	for key := range input.Values {
		given[key] = true
	}
	input.Extra = &details{given: given, asked: record.Values{noteField: pointed(note.Value)}}
	return input
}

func pointed(written *string) any {
	if written == nil {
		return nil
	}
	return *written
}

func readBody(owner *record.Entity, written json.RawMessage) (*records.Input, error) {
	var content any
	if err := payload.Decode(written, &content); err != nil {
		return nil, err
	}
	body, _ := content.(record.Values)
	if body == nil {
		body = record.Values{}
	}
	if text, isText := body[probabilityField].(string); isText {
		body[probabilityField] = nil
		if number, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil && !math.IsNaN(number) {
			body[probabilityField] = int64(math.Round(number))
		}
	}
	if code, isText := body[currencyField].(string); isText {
		body[currencyField] = strings.ToUpper(code)
	}
	ready, err := payload.Encode(body)
	if err != nil {
		return nil, err
	}
	return native.Body[request](owner, ready)
}

func parseTitle(text string) (any, error) {
	if utf8.RuneCountInString(text) > deals.LongestTitle {
		return nil, field.Problem(titleProblem)
	}
	return text, nil
}

func parseSource(text string) (any, error) { return native.Text(longestSource)(text) }

func parseProbability(text string) (any, error) {
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number < 0 || number > 100 {
		return nil, field.Problem("must be an integer between 0 and 100")
	}
	return number, nil
}

func parseDate(text string) (any, error) {
	day, err := time.Parse("2006-1-2", text)
	if err != nil {
		return nil, field.Problem(mustBeDate)
	}
	return clock.DayOf(day).String(), nil
}

type moveRequest struct {
	StageID string        `json:"stage_id"`
	Reason  *string       `json:"lost_reason_id"`
	Note    *string       `json:"lost_reason_note"`
	Fields  record.Values `json:"fields,default"`
}

type movePipelineRequest struct {
	PipelineID string        `json:"pipeline_id"`
	StageID    *string       `json:"stage_id"`
	Reason     *string       `json:"lost_reason_id"`
	Note       *string       `json:"lost_reason_note"`
	Fields     record.Values `json:"fields,default"`
}

type loseRequest struct {
	Reason *string `json:"lost_reason_id"`
	Note   *string `json:"lost_reason_note"`
}

type reopenRequest struct {
	StageID *string `json:"stage_id"`
}

var movable = []string{
	titleField, amountField, currencyField, probabilityField, expectedField, contactField, companyField, ownerField, sourceField, contractStartField, contractEndField,
}

func fieldValue(key string, value any) any {
	if key != probabilityField {
		if text, isText := value.(string); isText {
			return text
		}
		if value == nil {
			return nil
		}
		content, _ := payload.Encode(value)
		return string(content)
	}
	if text, isText := value.(string); isText && strings.TrimSpace(text) == "" {
		return nil
	}
	return value
}
