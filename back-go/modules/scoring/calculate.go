package scoring

import (
	"math"
	"slices"
	"time"
)

type occurrence struct {
	record string
	signal Signal
	at     time.Time
}

type result struct {
	record      string
	score       int32
	band        Band
	explanation []Contribution
	at          time.Time
}

func (r *result) blank() bool { return r.score == 0 && len(r.explanation) == 0 }

func (r *result) same(other *result) bool {
	return r.score == other.score && r.band == other.band && slices.Equal(r.explanation, other.explanation)
}

func decayed(points int32, days *int32, at, now time.Time) float64 {
	if days == nil || *days <= 0 {
		return float64(points)
	}
	age := max(math.Trunc(now.Sub(at).Seconds()), 0) / secondsPerDay
	return float64(points) * max(1-age/float64(*days), 0)
}

func (c *Criterion) earned(occurrences []occurrence, now time.Time) (points int32, count uint32) {
	var sum float64
	for _, happened := range occurrences {
		if happened.signal != *c.Signal {
			continue
		}
		if value := decayed(c.Points, c.DecayDays, happened.at, now); value != 0 {
			sum += value
			count++
		}
	}
	if c.MaxPoints != nil {
		limit := float64(*c.MaxPoints)
		if c.Points >= 0 {
			sum = min(sum, limit)
		} else {
			sum = max(sum, -limit)
		}
	}
	return int32(min(max(math.Round(sum), math.MinInt32), math.MaxInt32)), count
}

func (m *Model) calculate(record string, matched map[string]bool, occurrences []occurrence, now time.Time) *result {
	found := &result{record: record, at: now}
	var total int64
	for index := range m.Criteria {
		criterion := &m.Criteria[index]
		points, count := criterion.Points, uint32(1)
		if criterion.Kind == behavior {
			points, count = criterion.earned(occurrences, now)
		} else if !matched[criterion.ID] {
			continue
		}
		if count == 0 || points == 0 {
			continue
		}
		total += int64(points)
		found.explanation = append(found.explanation, Contribution{criterion.ID, criterion.Key, criterion.Label, criterion.Kind, points, count})
	}
	found.score = int32(min(max(total, math.MinInt32), math.MaxInt32))
	found.band = m.bands().of(found.score)
	return found
}
