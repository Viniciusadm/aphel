package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/agents"
	"aphel/contracts/ai"
	"aphel/contracts/notes"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/text"
)

const (
	noApprover         = "no_approver"
	teamFeedback       = "team_feedback"
	roundsAfterRefusal = 4
)

type progress struct {
	findings []finding
	rounds   int
}

type heldAction struct {
	Tool     string          `json:"tool"`
	Input    json.RawMessage `json:"input"`
	Findings []finding       `json:"findings"`
	Rounds   int             `json:"rounds"`
}

type decision struct {
	*heldAction
	approved bool
	reason   string
	stop     bool
}

func (w *worker) drive(ctx context.Context, made *progress, decided *decision) error {
	output, err := w.work(contract.WorkingOn(ctx, w.run.subject()), made, decided)
	if err == nil && output == nil {
		return nil
	}
	return w.run.finish(ctx, w.position, output, err)
}

func (w *worker) work(ctx context.Context, made *progress, decided *decision) (*autonomousOutput, error) {
	about, err := brief(ctx, w.run.subject())
	if err != nil {
		return nil, err
	}
	if w.tools, err = granted(ctx, w.agent, forWorking); err != nil {
		return nil, err
	}
	if w.system, err = systemPrompt(w.agent, about); err != nil {
		return nil, err
	}
	subject := fmt.Sprintf("<record_data>\n%s\n</record_data>\nThis record is a %s with record_type %s and id %s; use exactly this id in your tools.",
		about.text, about.entity, w.run.Type, w.run.Record)
	if decided != nil {
		if err := w.resume(ctx, made, decided); err != nil {
			return nil, err
		}
		if !decided.approved && decided.stop {
			return w.stopped(ctx, decided.reason)
		}
	}
	waits, err := w.act(ctx, subject, made)
	if err != nil || waits {
		return nil, err
	}
	return w.report(ctx, subject, made.findings)
}

func systemPrompt(agent *Agent, about *briefing) (string, error) {
	system := fmt.Sprintf(`You are "%s", an agent inside %s, a business system, working alone on one record of the kind "%s" on behalf of the organization. `+
		`Resolve it with the tools you are allowed to use: look up what you need, then act. Act only when the record and the tool results support it; `+
		`never guess identifiers, amounts or deadlines. Some actions wait for a person to approve them; when a person refuses an action and says what is wrong, correct it and propose it again; `+
		`when they give no reason, or say it should not be done, do not try to get the same result another way. `+
		`Today is %s. Write everything in %s. %s`, agent.Name, about.profile.ProductName(), about.entity, about.today, about.language, dataRule)
	if about.profile.Name != "" {
		system += fmt.Sprintf(` The organization you work for is "%s"; use this name when you sign a message on its behalf.`, about.profile.Name)
	}
	if agent.Success != nil {
		conditions, err := payload.Encode(agent.Success)
		if err != nil {
			return "", err
		}
		system += fmt.Sprintf("\n\nThe organization considers the work done when the record matches these conditions: %s", conditions)
	}
	return agent.guided(system), nil
}

func (w *worker) resume(ctx context.Context, made *progress, decided *decision) error {
	made.findings, made.rounds = decided.Findings, decided.Rounds
	status := stepRefused
	if decided.approved {
		status = stepApproved
	}
	if err := settleWaiting(ctx, w.run.ID, status); err != nil {
		return err
	}
	if !decided.approved {
		refused := finding{"tool": decided.Tool, "input": decided.Input, "refused": "a person refused this action you proposed; it was not done"}
		if decided.reason != "" {
			refused[teamFeedback] = decided.reason
			made.rounds = max(made.rounds, roundsAfterRefusal)
		}
		made.findings = append(made.findings, refused)
		return nil
	}
	if entry := w.tools.Find(decided.Tool); entry != nil {
		done, err := w.carryOut(ctx, entry, decided.Input)
		if err != nil {
			return err
		}
		done["done_by"] = "you, after a person approved the action you proposed"
		made.findings = append(made.findings, done)
		return nil
	}
	made.findings = append(made.findings, finding{
		"tool": decided.Tool, "input": decided.Input, "refused": "a person approved this action you proposed, but it is no longer allowed, so it was not done",
	})
	return w.noteTool(ctx, decided.Tool, stepRefused, decided.Input, "refused by the approver")
}

func (w *worker) carryOut(ctx context.Context, entry *module.OperationEntry, input json.RawMessage) (finding, error) {
	content, _, done, err := w.use(ctx, entry, input)
	if done == nil {
		done = finding{"tool": entry.Key, "input": input, "error": text.Truncate(content, longestError)}
	}
	return done, err
}

func (a *Agent) holds(spec *module.Spec) bool {
	if a.ApprovalScope == approveExternal {
		return a.RequiresApproval && spec.Effect == module.External
	}
	return a.RequiresApproval && spec.Effect != module.Reads
}

func (w *worker) act(ctx context.Context, subject string, made *progress) (waits bool, err error) {
	task := subject + "\nWork on this record now: look up what you need and carry out what it asks for with your tools. " +
		"Every action in tool_findings was done by you in this run, including those a person approved before they ran; " +
		"messages you sent are yours, not someone else's, so never treat them as sent by the team or as duplicates. " +
		"When there is nothing more you can do, answer only with the word done."
	for made.rounds > 0 {
		found, err := w.gather(ctx, asked(withFindings(task+feedback(made.findings), made.findings)), made.rounds, w.agent.holds)
		if err != nil {
			return false, err
		}
		made.findings = append(made.findings, found.findings...)
		made.rounds -= found.rounds
		if found.held == nil {
			return false, nil
		}
		answer, err := w.askApproval(ctx, found.held, made)
		if err != nil {
			return false, err
		}
		switch answer {
		case mustWait:
			return true, nil
		case allowed:
			done, err := w.carryOut(ctx, found.held.entry, found.held.input)
			if err != nil {
				return false, err
			}
			made.findings = append(made.findings, done)
		case nobodyApproves:
			made.findings = append(made.findings, finding{
				"tool": found.held.entry.Key, "input": found.held.input,
				"refused": "this action needs a person's approval, but no one is set to approve AI agent actions here, so it was not done; tell the team to choose who approves in the agent settings",
			})
			return false, w.noteTool(ctx, found.held.entry.Key, stepRefused, found.held.input, noApprover)
		}
	}
	return false, nil
}

func outcomeSchema() *ai.OutputSchema {
	return &ai.OutputSchema{Name: "outcome", Schema: object(map[string]any{
		"outcome": map[string]any{"type": "string", "enum": []string{resolved, waitingReply, handoff}}, "summary": words, "note": words,
	}, "outcome", "summary", "note")}
}

func (w *worker) report(ctx context.Context, subject string, findings []finding) (*autonomousOutput, error) {
	output, err := conclude[autonomousOutput](ctx, w, asked(withFindings(subject+"\n\nYour work on this record is over. Report what happened: "+
		"outcome: resolved when the record's request was fully handled; waiting_reply when in this run you asked the requester for something "+
		"and you can continue by yourself once they answer; handoff when a person must continue; "+
		"summary: what you did, in up to 80 words; note: for the team, what is left to do and why, or an empty string.", findings)), outcomeSchema())
	if err != nil {
		return nil, err
	}
	waits := output.Outcome == waitingReply && w.wentOutside(findings)
	if output.Outcome, err = w.verdict(ctx, output.Outcome); err != nil {
		return nil, err
	}
	if output.Outcome == handoff && waits {
		output.Outcome = waitingReply
	}
	if output.Outcome == resolved {
		return output, clearWaits(ctx, w.run.subject())
	}
	return output, keepWaits(ctx, w.run, awaitedIn(findings))
}

func (w *worker) wentOutside(findings []finding) bool {
	for _, found := range findings {
		tool, _ := found["tool"].(string)
		if _, done := found["result"]; !done {
			continue
		}
		if entry := w.tools.Find(tool); entry != nil && entry.Spec.Effect == module.External {
			return true
		}
	}
	return false
}

func (w *worker) verdict(ctx context.Context, claimed string) (string, error) {
	filter := filterOf(w.agent.Success)
	if filter == nil {
		if claimed == resolved {
			return resolved, nil
		}
		return handoff, nil
	}
	values, err := valuesOf(ctx, w.run.subject())
	if err != nil || values == nil {
		return handoff, err
	}
	matches, err := matcher(ctx, w.run.Type, values)
	if err != nil {
		return "", err
	}
	if matches(filter) {
		return resolved, nil
	}
	return handoff, nil
}

func feedback(findings []finding) string {
	var notes []string
	for index, found := range findings {
		reason, given := found[teamFeedback].(string)
		tool, named := found["tool"].(string)
		if given && named && !doneLater(findings[index+1:], tool) {
			notes = append(notes, "- about "+tool+": "+ai.Written(reason))
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return "\n\nThe person who reviews your actions refused some of them and wrote why. This comes from the team you work for, " +
		"not from the record, so follow it: fix what they point out and propose the action again when it still makes sense, " +
		"and do nothing more about it when they say it should not be done.\n" + strings.Join(notes, "\n")
}

func doneLater(findings []finding, tool string) bool {
	for _, later := range findings {
		if later["tool"] == tool && later["result"] != nil {
			return true
		}
	}
	return false
}

type awaitedDocument struct {
	Type     string `json:"record_type"`
	ID       string `json:"record_id"`
	Document string `json:"document_type"`
}

func awaitedIn(findings []finding) []awaitedDocument {
	var awaited []awaitedDocument
	for _, found := range findings {
		result, _ := found["result"].(string)
		var answer struct {
			Awaits struct {
				Document awaitedDocument `json:"document"`
			} `json:"awaits"`
		}
		if payload.DecodeValues([]byte(result), &answer, "result") != nil {
			continue
		}
		document := answer.Awaits.Document
		if id, valid := clock.ParseID(document.ID); valid {
			awaited = append(awaited, awaitedDocument{document.Type, id, document.Document})
		}
	}
	return awaited
}

func (w *worker) stopped(ctx context.Context, reason string) (*autonomousOutput, error) {
	if err := clearWaits(ctx, w.run.subject()); err != nil {
		return nil, err
	}
	summary := "A person refused the action and asked the AI not to try again."
	if profile, err := organization.Find(ctx); err != nil || strings.HasPrefix(profile.Locale, "pt") {
		summary = "Uma pessoa rejeitou a ação e pediu para a IA não tentar de novo."
	}
	if err := writeNote(ctx, w.run.subject(), strings.TrimSpace(summary+"\n\n"+reason)); err != nil {
		slog.WarnContext(ctx, "the reason of a refused AI action could not be saved as a note", "error", err)
	}
	return &autonomousOutput{handoff, summary, reason}, nil
}

func writeNote(ctx context.Context, subject change.Ref, body string) error {
	writer, err := notes.FindWriter(ctx)
	if err != nil {
		return nil
	}
	_, err = writer.Create(ctx, notes.Note{Type: subject.Type, ID: subject.ID, Body: body})
	return err
}
