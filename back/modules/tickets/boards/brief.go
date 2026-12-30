package boards

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/dashboard"
	"aphel/modules/tickets/desk"
	"aphel/payload"
	"aphel/tenant"
)

const (
	briefKey       = "tickets.operations_brief"
	briefTokens    = 300
	briefLasts     = 10 * time.Minute
	mostAlerts     = 8
	fewestIdle     = 3
	heavyLoad      = 10
	imbalance      = 3
	briefPrompt    = "Você resume a situação de uma central de serviços para um painel de TV. Use só os números recebidos. Escreva em português, no máximo 3 frases curtas, apontando acúmulos, atrasos, gargalos e sugestões de redistribuição. Não invente dados nem cite pessoas."
	everyone       = "all"
	kindBreached   = "breached"
	kindCritical   = "critical"
	kindUnassigned = "unassigned"
	kindImbalance  = "imbalance"
)

var (
	briefTask = ai.Task{Key: briefKey, Tier: ai.Fast, LabelPT: "Situação da operação no painel", LabelEN: "Operations status on boards"}
	briefs    = tenant.NewLocal(func() *briefCache { return &briefCache{known: map[string]summary{}} })
)

type summary struct {
	at   time.Time
	text *string
}

type briefCache struct {
	lock  sync.Mutex
	known map[string]summary
}

func (c *briefCache) find(key string, now time.Time) (*string, bool) {
	c.lock.Lock()
	defer c.lock.Unlock()
	kept, known := c.known[key]
	return kept.text, known && now.Sub(kept.at) < briefLasts
}

func (c *briefCache) keep(key string, now time.Time, text *string) {
	c.lock.Lock()
	defer c.lock.Unlock()
	for known, kept := range c.known {
		if now.Sub(kept.at) >= briefLasts {
			delete(c.known, known)
		}
	}
	c.known[key] = summary{now, text}
}

type alert struct {
	Kind       string   `json:"kind"`
	Team       *string  `json:"team"`
	Count      int      `json:"count"`
	Open       *int     `json:"open,omitempty"`
	OtherTeam  **string `json:"other_team,omitempty"`
	OtherCount *int     `json:"other_count,omitempty"`
}

func alertsOf(loads []*teamLoad) []alert {
	alerts := []alert{}
	for _, load := range loads {
		if load.Breached > 0 {
			alerts = append(alerts, alert{Kind: kindBreached, Team: load.Team, Count: load.Breached})
		}
		if load.Critical > 0 {
			alerts = append(alerts, alert{Kind: kindCritical, Team: load.Team, Count: load.Critical})
		}
		if load.Unassigned >= fewestIdle && load.Unassigned*2 >= load.Open {
			alerts = append(alerts, alert{Kind: kindUnassigned, Team: load.Team, Count: load.Unassigned, Open: &load.Open})
		}
	}
	if len(loads) > 1 {
		most, least := loads[0], loads[0]
		for _, load := range loads {
			if load.Open >= most.Open {
				most = load
			}
			if load.Open < least.Open {
				least = load
			}
		}
		if most.Open >= heavyLoad && most.Open >= least.Open*imbalance {
			alerts = append(alerts, alert{Kind: kindImbalance, Team: most.Team, Count: most.Open, OtherTeam: &least.Team, OtherCount: &least.Open})
		}
	}
	return alerts[:min(len(alerts), mostAlerts)]
}

type sector struct {
	Team       *string `json:"setor"`
	Open       int     `json:"abertos"`
	Unassigned int     `json:"sem_responsavel"`
	Breached   int     `json:"vencidos"`
	Critical   int     `json:"criticos"`
	Warning    int     `json:"atencao"`
	Oldest     int64   `json:"mais_antigo_horas"`
}

type briefBoard struct {
	Summary     *string      `json:"summary"`
	Alerts      []alert      `json:"alerts"`
	GeneratedAt clock.Moment `json:"generated_at"`
}

func brief(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
	loads, err := teamLoads(ctx, view)
	if err != nil {
		return nil, err
	}
	sectors := make([]sector, len(loads))
	for index, load := range loads {
		sectors[index] = sector{load.Team, load.Open, load.Unassigned, load.Breached, load.Critical, load.Warning, load.Oldest}
	}
	written, err := payload.Encode(map[string]any{"setores": sectors})
	if err != nil {
		return nil, err
	}
	key := everyone
	if view.Subject != nil {
		key = view.Subject.ID
	}
	board := &briefBoard{Alerts: alertsOf(loads), GeneratedAt: clock.Moment{Time: view.Now}}
	board.Summary, err = summaryOf(ctx, key+":"+string(written), string(written), view.Now)
	return board, err
}

func summaryOf(ctx context.Context, key, written string, now time.Time) (*string, error) {
	cache, err := briefs.In(ctx)
	if err != nil {
		return nil, err
	}
	if kept, known := cache.find(key, now); known {
		return kept, nil
	}
	text := summarized(desk.AsSystem(ctx), written)
	cache.keep(key, now, text)
	return text, nil
}

func summarized(ctx context.Context, written string) *string {
	gateway, err := ai.FindGateway(ctx)
	if err != nil {
		return nil
	}
	warmth := float32(0.2)
	outcome, err := gateway.Complete(ctx, ai.Options{Task: briefKey}, ai.Request{
		System: briefPrompt, Messages: []ai.Message{ai.Says(ai.User, written)}, MaxTokens: briefTokens, Temperature: &warmth,
	})
	if err != nil {
		slog.DebugContext(ctx, "no summary of the operation", "error", err)
		return nil
	}
	return desk.Pointer(strings.TrimSpace(outcome.Response.Text))
}
