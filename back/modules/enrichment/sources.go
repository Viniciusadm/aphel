package enrichment

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/fault"
	"aphel/limit"
	"aphel/module"
	"aphel/payload"
)

const (
	sourcePoint    = "enrichment.source"
	byCNPJ         = "cnpj"
	byPostalCode   = "postal_code"
	usualPriority  = 100
	longestValue   = 500
	longestSource  = 32
	longestKey     = 64
	longestProblem = 300

	codeNotFound      = "enrichment_not_found"
	codeSourceLimited = "enrichment_source_rate_limited"
	codeUnavailable   = "enrichment_source_unavailable"
	codeNoSource      = "enrichment_no_source"
)

type fetched struct {
	Source string
	Data   map[string]string
}

type offer struct {
	Identifier string `json:"identifier"`
	Priority   *int64 `json:"priority"`
	Most       *int64 `json:"max_per_minute"`
}

type source struct {
	module.Contribution
	priority int64
	most     int64
}

func sourcesOf(ctx context.Context, identifier string) ([]source, error) {
	contributed, err := module.Contributions(ctx, sourcePoint)
	if err != nil {
		return nil, err
	}
	var sources []source
	for _, known := range contributed {
		var offered offer
		if json.Unmarshal(known.Data, &offered) != nil || offered.Identifier != identifier {
			continue
		}
		found := source{Contribution: known, priority: usualPriority}
		if offered.Priority != nil {
			found.priority = *offered.Priority
		}
		if offered.Most != nil {
			found.most = *offered.Most
		}
		sources = append(sources, found)
	}
	slices.SortStableFunc(sources, func(left, right source) int {
		return cmp.Or(cmp.Compare(left.priority, right.priority), cmp.Compare(left.Name, right.Name))
	})
	return sources, nil
}

func unknown(identifier string) error {
	return fault.New(fault.NotFound, codeNotFound, map[string]string{byCNPJ: "CNPJ", byPostalCode: "CEP"}[identifier]+" não encontrado na fonte de dados")
}

func sourceLimited() error {
	return fault.New(fault.RateLimited, codeSourceLimited, "a fonte de dados limitou as consultas; tente novamente em alguns minutos")
}

func withinLimit(ctx context.Context, key string, most int) (bool, error) {
	decision, err := limit.Limiter{Scope: moduleKey, Limit: most, Window: time.Minute}.Hit(ctx, moduleKey+":"+key)
	return decision.Allowed, err
}

type answer struct {
	Error  *problem       `json:"error"`
	Source string         `json:"source,default"`
	Data   map[string]any `json:"data,default"`
}

type problem struct {
	Code    string  `json:"code,default"`
	Message *string `json:"message"`
}

func (p *problem) failure(identifier string) error {
	switch p.Code {
	case "not_found":
		return unknown(identifier)
	case "rate_limited":
		return sourceLimited()
	}
	message := "a fonte de dados não está disponível"
	if p.Message != nil {
		message = shortened(*p.Message, longestProblem)
	}
	return fault.New(fault.Unavailable, codeUnavailable, message)
}

func shortened(written string, longest int) string {
	letters := []rune(written)
	return string(letters[:min(len(letters), longest)])
}

func cleaned(data map[string]any) map[string]string {
	kept := map[string]string{}
	for key, value := range data {
		written, isText := value.(string)
		if !isText {
			switch value.(type) {
			case int64, uint64, float64:
				encoded, _ := payload.Encode(value)
				written = string(encoded)
			}
		}
		if written = strings.TrimSpace(written); written != "" && len(key) <= longestKey {
			kept[key] = shortened(written, longestValue)
		}
	}
	return kept
}

func (s *source) ask(ctx context.Context, identifier, value string) (*fetched, error) {
	if s.most > 0 {
		if allowed, err := withinLimit(ctx, "source:"+s.Name, int(s.most)); err != nil {
			return nil, err
		} else if !allowed {
			return nil, sourceLimited()
		}
	}
	output, err := s.Call(ctx, map[string]string{"op": "lookup", "identifier": identifier, "value": value})
	if err != nil {
		return nil, fault.New(fault.Unavailable, codeUnavailable, fmt.Sprintf("a fonte de dados falhou: %v", err))
	}
	var answered answer
	if err := payload.Decode(output, &answered); err != nil {
		return nil, unknown(identifier)
	}
	if answered.Error != nil {
		return nil, answered.Error.failure(identifier)
	}
	data := cleaned(answered.Data)
	if len(data) == 0 {
		return nil, unknown(identifier)
	}
	return &fetched{shortened(cmp.Or(strings.TrimSpace(answered.Source), s.Name), longestSource), data}, nil
}

func fetch(ctx context.Context, identifier, value string) (*fetched, error) {
	sources, err := sourcesOf(ctx, identifier)
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, fault.New(fault.Conflict, codeNoSource, "nenhuma fonte de dados instalada para esta consulta; instale um plugin de dados públicos")
	}
	var last error
	for index := range sources {
		found, err := sources[index].ask(ctx, identifier, value)
		if err == nil {
			return found, nil
		}
		if last == nil || !fault.Is(last, codeNotFound) {
			last = err
		}
	}
	return nil, last
}
