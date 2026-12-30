package teaching

import (
	"context"
	"strings"
	"time"
	"unicode"

	"aphel/clock"
	"aphel/contracts/aiknowledge"
	"aphel/modules/ai/agents"
	"aphel/records"
	"aphel/text"
)

const (
	noticedPeriod = 30 * 24 * time.Hour
	mostGaps      = 20
	gapsRead      = mostGaps * 5
	alike         = 0.75
	shortestWord  = 3
)

type attentionRule struct {
	ID         string  `json:"id"`
	Text       string  `json:"text"`
	ScopeLabel string  `json:"scope_label"`
	OtherID    *string `json:"other_id"`
	OtherText  *string `json:"other_text"`
}

type attentionGap struct {
	Type   string      `json:"record_type"`
	Record string      `json:"record_id"`
	Agent  string      `json:"agent"`
	Text   string      `json:"text"`
	At     clock.Exact `json:"at"`
}

type attention struct {
	Repeated     []attentionRule `json:"repeated"`
	Unused       []attentionRule `json:"unused"`
	WithoutPlace []attentionRule `json:"without_place"`
	Full         bool            `json:"general_rules_full"`
	Gaps         []attentionGap  `json:"gaps"`
}

func wordsIn(written string) map[string]bool {
	found := map[string]bool{}
	for _, word := range strings.FieldsFunc(text.Fold(written), func(letter rune) bool { return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) }) {
		if len([]rune(word)) >= shortestWord {
			found[word] = true
		}
	}
	return found
}

func likeness(left, right map[string]bool) float64 {
	shared := 0
	for word := range left {
		if right[word] {
			shared++
		}
	}
	if all := len(left) + len(right) - shared; all > 0 {
		return float64(shared) / float64(all)
	}
	return 0
}

func (p *places) notice(known, other *rule) attentionRule {
	noticed := attentionRule{ID: known.ID, Text: known.Text, ScopeLabel: p.label(known)}
	if other != nil {
		noticed.OtherID, noticed.OtherText = &other.ID, &other.Text
	}
	return noticed
}

func (p *places) review(rules []rule, now time.Time) *attention {
	noticed := &attention{Repeated: []attentionRule{}, Unused: []attentionRule{}, WithoutPlace: []attentionRule{}}
	bags := make([]map[string]bool, len(rules))
	old, everywhere := now.Add(-noticedPeriod), 0
	for index := range rules {
		known := &rules[index]
		bags[index] = wordsIn(known.Text)
		for earlier := range index {
			if known.overlaps(&rules[earlier]) && likeness(bags[index], bags[earlier]) >= alike {
				noticed.Repeated = append(noticed.Repeated, p.notice(known, &rules[earlier]))
				break
			}
		}
		if known.unusedSince(old) {
			noticed.Unused = append(noticed.Unused, p.notice(known, nil))
		}
		if _, found := p.describe(known.ScopeKind, known.ScopeID); !found {
			noticed.WithoutPlace = append(noticed.WithoutPlace, p.notice(known, nil))
		}
		if known.ScopeKind == aiknowledge.ScopeAll {
			everywhere += known.size()
		}
	}
	noticed.Full = everywhere > longestBlock/2
	return noticed
}

func gaps(ctx context.Context, since time.Time) ([]attentionGap, error) {
	handed, err := agents.Handoffs(ctx, since, gapsRead)
	if err != nil {
		return nil, err
	}
	found, seen := []attentionGap{}, map[string]bool{}
	for _, gap := range handed {
		if len(found) == mostGaps {
			break
		}
		if seen[gap.Subject.ID] || gap.Text == "" {
			continue
		}
		if _, err := records.Accessible(ctx, gap.Subject.Type, gap.Subject.ID, records.Reading); err != nil {
			continue
		}
		seen[gap.Subject.ID] = true
		found = append(found, attentionGap{gap.Subject.Type, gap.Subject.ID, gap.Agent, gap.Text, gap.At})
	}
	return found, nil
}

func needingAttention(ctx context.Context) (*attention, error) {
	places, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := activeRules(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	noticed := places.review(rules, now)
	noticed.Gaps, err = gaps(ctx, now.Add(-noticedPeriod))
	return noticed, err
}
