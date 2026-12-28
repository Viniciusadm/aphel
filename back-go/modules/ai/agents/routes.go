package agents

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/httpapi"
)

type copilotQuery struct {
	Type   string `query:"record_type"`
	Record string `query:"record_id"`
}

func Routes(r *httpapi.Group) {
	r.Get("/ai-agents/tools", managing(http.StatusOK, func(r *http.Request) (any, error) { return toolCatalog(r.Context()) }))
	r.Get("/ai-agents/agents", managing(http.StatusOK, func(r *http.Request) (any, error) { return listAgents(r.Context()) }))
	r.Post("/ai-agents/agents", saving(http.StatusCreated, func(ctx context.Context, _ string, input *agentInput) (*Agent, error) { return createAgent(ctx, input) }))
	r.Put("/ai-agents/agents/{id}", saving(http.StatusOK, updateAgent))
	r.Delete("/ai-agents/agents/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), manage); err != nil {
			return err
		}
		return httpapi.Done(w, deleteAgent(r.Context(), r.PathValue("id")))
	})
	r.Get("/ai-agents/copilot", answerCopilot)
	r.Post("/ai-agents/runs", answerNewRun)
	r.Get("/ai-agents/runs/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), use); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(showRun(r.Context(), r.PathValue("id")))
	})
}

func managing(status int, read func(*http.Request) (any, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), manage); err != nil {
			return err
		}
		return httpapi.Respond(w, status)(read(r))
	}
}

func saving(status int, save func(context.Context, string, *agentInput) (*Agent, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[agentInput](w, r)
		if err != nil {
			return err
		}
		return managing(status, func(r *http.Request) (any, error) {
			saved, err := save(r.Context(), r.PathValue("id"), &input)
			if err != nil {
				return nil, err
			}
			return saved, labelled(r.Context(), saved)
		})(w, r)
	}
}

func listAgents(ctx context.Context) ([]Agent, error) {
	known, err := All(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]*Agent, len(known))
	for index := range known {
		shown[index] = &known[index]
	}
	if known == nil {
		known = []Agent{}
	}
	return known, labelled(ctx, shown...)
}

func answerCopilot(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[copilotQuery](r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), use); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(copilotOf(r.Context(), wanted.Type, wanted.Record))
}

func answerNewRun(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[runInput](w, r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), use); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(runCopilot(r.Context(), &input))
}
