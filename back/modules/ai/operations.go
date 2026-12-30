package ai

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/ai/gateway"
)

const (
	completeText = "Free completion with the configured AI provider, counted in the daily and per-user limits and logged as feature plugin: { system?, prompt } or { system?, messages: [{ role: user|assistant, content }] }, max_tokens? (1-4096, default 1024), temperature? (0-1) -> { text, input_tokens, output_tokens, provider, model }"
	summaryText  = "AI summary of a record the actor can read: { record_type: contact|company|deal, record_id } -> { text, sources, provider, model }"
	actionsText  = "Up to 5 suggested next actions for a record: { record_type: contact|company|deal, record_id } -> { suggestions: [{ title, due_in_days, reason }], sources, provider, model }"
	composeText  = "Write or rewrite a text: { context: note|email|message, instruction, draft?, record_type?, record_id? } -> { text, sources, provider, model }"
)

func using[I, O any](run func(context.Context, I) (O, error)) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (output O, err error) {
		if err := access.Require(ctx, gateway.Use); err != nil {
			return output, err
		}
		return run(ctx, input)
	}
}

func answering[I, O any](run func(context.Context, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(using(run)(r.Context(), input))
	}
}

func operation[I, O any](key, description string, run func(context.Context, I) (O, error)) *module.OperationEntry {
	return module.Handle(module.Operation[I, O]{Key: key}, module.Spec{Description: description, Effect: module.External}, using(run))
}

func operations() []any {
	return []any{
		operation("ai.complete", completeText, completePrompt),
		operation(summaryTask, summaryText, summarize),
		operation(actionsTask, actionsText, suggest),
		operation(composeTask, composeText, compose),
	}
}

func routes(r *httpapi.Group) {
	gateway.Routes(r)
	r.Post("/ai/summary", answering(summarize))
	r.Post("/ai/next-actions", answering(suggest))
	r.Post("/ai/compose", answering(compose))
	r.Post("/ai/query", answering(answerQuestion))
}
