package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/approvals"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/tenant"
	"aphel/text"
)

const (
	actionMoment   approvals.Moment = "ai_agent_action"
	longestComment                  = 20_000
	longLine                        = 80
)

type permission int

const (
	allowed permission = iota
	mustWait
	nobodyApproves
)

var errNotRequired = errors.New("no approval is required")

func moments(context.Context) ([]approvals.MomentDefinition, error) {
	return []approvals.MomentDefinition{{Moment: actionMoment, Label: "AI agent action", Target: approvals.SubjectTarget}}, nil
}

func (w *worker) askApproval(ctx context.Context, held *heldCall, made *progress) (permission, error) {
	gate, enabled, err := module.Provider[approvals.Gate](ctx)
	if err != nil || !enabled {
		return nobodyApproves, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nobodyApproves, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nobodyApproves, err
	}
	comment := text.Truncate(strings.TrimRight(fmt.Sprintf("%s: %s\n\n%s", w.run.AgentName, toolLabel(held.entry, held.entry.Key, profile.Locale),
		readableInput(held.input, profile.Locale)), " \n\t"), longestComment)
	action, approved := clock.NewID(), false
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		outcome, err := gate.Submit(ctx, tx, approvals.Submission{
			Checkpoint: approvals.Checkpoint{Record: w.run.subject(), Moment: actionMoment, TargetID: &action}, Comment: &comment,
		})
		if err != nil {
			return err
		}
		if !outcome.Required {
			return errNotRequired
		}
		if approved = outcome.Approved; approved {
			return nil
		}
		findings := made.findings
		if findings == nil {
			findings = []finding{}
		}
		return holdRun(ctx, tx, w.run.ID, action, &heldAction{held.entry.Key, held.input, findings, made.rounds})
	})
	switch {
	case errors.Is(err, errNotRequired):
		return nobodyApproves, nil
	case err != nil:
		return nobodyApproves, err
	case approved:
		return allowed, nil
	}
	w.run.Status = runWaiting
	return mustWait, w.noteTool(ctx, held.entry.Key, stepWaiting, held.input, "")
}

var inputLabels = map[string][2]string{
	"body": {"Mensagem", "Message"}, "message": {"Mensagem", "Message"}, "subject": {"Assunto", "Subject"}, "file_name": {"Anexo", "Attachment"},
	"title": {"Título", "Title"}, "description": {"Descrição", "Description"}, "note": {"Nota", "Note"}, "stage": {"Etapa", "Stage"},
	"priority": {"Prioridade", "Priority"}, "document_type": {"Tipo de documento", "Document type"},
}

func inputLabel(key, locale string) string {
	known, listed := inputLabels[key]
	switch {
	case !listed:
		return strings.ReplaceAll(key, "_", " ")
	case strings.HasPrefix(strings.ToLower(locale), "pt"):
		return known[0]
	}
	return known[1]
}

func readableInput(input json.RawMessage, locale string) string {
	var content any
	if payload.Decode(input, &content) != nil {
		return ""
	}
	values, isObject := content.(map[string]any)
	if !isObject {
		written, isText := content.(string)
		switch {
		case content == nil:
			return ""
		case isText:
			return strings.TrimSpace(written)
		}
		return ai.Written(content)
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		if key != "id" && !strings.HasSuffix(key, "_id") && key != "record_type" && values[key] != nil {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var lines []string
	for _, key := range keys {
		written, isText := values[key].(string)
		trimmed := strings.TrimSpace(written)
		switch {
		case !isText:
			lines = append(lines, inputLabel(key, locale)+": "+ai.Written(values[key]))
		case trimmed == "":
		case strings.Contains(written, "\n") || len([]rune(written)) > longLine:
			lines = append(lines, trimmed)
		default:
			lines = append(lines, inputLabel(key, locale)+": "+trimmed)
		}
	}
	return strings.Join(lines, "\n\n")
}

func answered(kind string) bool {
	return kind == approvals.EventApproved || kind == approvals.EventRejected || kind == approvals.EventCancelled
}

type approvalEvent struct {
	Moment   any `json:"moment,default"`
	Target   any `json:"target_id,default"`
	Comment  any `json:"resolution_comment,default"`
	Finished any `json:"final,default"`
}

func stillPending(ctx context.Context, subject change.Ref, action string) (bool, error) {
	gate, enabled, err := module.Provider[approvals.Gate](ctx)
	if err != nil || !enabled {
		return false, err
	}
	requests, err := gate.RequestsFor(ctx, subject)
	return slices.ContainsFunc(requests, func(request approvals.Request) bool {
		return request.TargetID != nil && *request.TargetID == action && request.Status == approvals.Pending
	}), err
}

func consumeApproval(ctx context.Context, event change.Event) error {
	var told approvalEvent
	if err := payload.DecodeValues(event.Payload, &told, "approval event"); err != nil {
		return err
	}
	target, _ := told.Target.(string)
	action, valid := clock.ParseID(target)
	if told.Moment != string(actionMoment) || event.Record == nil || !valid {
		return nil
	}
	approved := event.Type == approvals.EventApproved
	if approved {
		if pending, err := stillPending(ctx, *event.Record, action); err != nil || pending {
			return err
		}
	}
	made, held, err := claimHeld(ctx, action)
	if err != nil || made == nil {
		return err
	}
	agent, err := findAgent(ctx, made.Agent)
	if err != nil {
		return err
	}
	if agent == nil {
		return made.finish(ctx, 0, nil, fault.New(fault.NotFound, codeNoAgent, "the AI agent was deleted while its action waited for approval"))
	}
	position, err := lastPosition(ctx, made.ID)
	if err != nil {
		return err
	}
	comment, _ := told.Comment.(string)
	w := &worker{run: made, agent: agent, task: AutonomousTask, position: position}
	return w.drive(working(ctx, agent), &progress{}, &decision{held, approved, strings.TrimSpace(comment), told.Finished == true})
}
