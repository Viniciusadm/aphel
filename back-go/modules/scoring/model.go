package scoring

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/query"
)

const (
	mostModels         = 50
	mostCriteria       = 50
	longestName        = 120
	longestDescription = 500
	longestLabel       = 120
	longestBase        = 56
	mostPoints         = 1000
	highestCap         = 100_000
	mostDecayDays      = 3650
	highestThreshold   = 1_000_000
	usualWarm          = 30
	usualHot           = 70
	secondsPerDay      = 86_400.0
)

type Band string

const (
	cold Band = "cold"
	warm Band = "warm"
	hot  Band = "hot"
)

var ranks = map[Band]int{cold: 0, warm: 1, hot: 2}

type Kind string

const (
	profile  Kind = "profile"
	behavior Kind = "behavior"
)

func (Kind) Choices() []string { return []string{string(profile), string(behavior)} }

type Signal string

const (
	emailOpened   Signal = "email_opened"
	emailClicked  Signal = "email_clicked"
	emailReplied  Signal = "email_replied"
	meetingBooked Signal = "meeting_booked"
	formSubmitted Signal = "form_submitted"
	callConnected Signal = "call_connected"
)

func (Signal) Choices() []string {
	return []string{string(emailOpened), string(emailClicked), string(emailReplied), string(meetingBooked), string(formSubmitted), string(callConnected)}
}

type Bands struct {
	Warm int32
	Hot  int32
}

func (b Bands) of(score int32) Band {
	switch {
	case score >= b.Hot:
		return hot
	case score >= b.Warm:
		return warm
	}
	return cold
}

type Criterion struct {
	ID        string        `json:"id" db:"id,key"`
	ModelID   string        `json:"-" db:"model_id,fixed"`
	Key       string        `json:"key" db:"key"`
	Label     string        `json:"label" db:"label"`
	Kind      Kind          `json:"kind" db:"kind"`
	Filter    *query.Filter `json:"filter" db:"filter"`
	Signal    *Signal       `json:"signal" db:"signal"`
	Points    int32         `json:"points" db:"points"`
	MaxPoints *int32        `json:"max_points" db:"max_points"`
	DecayDays *int32        `json:"decay_days" db:"decay_days"`
	Position  int           `json:"position" db:"position"`
}

type criterionSnapshot struct {
	Key       string        `json:"key"`
	Label     string        `json:"label"`
	Kind      Kind          `json:"kind"`
	Points    int32         `json:"points"`
	Filter    *query.Filter `json:"filter"`
	Signal    *Signal       `json:"signal"`
	MaxPoints *int32        `json:"max_points"`
	DecayDays *int32        `json:"decay_days"`
}

func snapshots(criteria []Criterion) []criterionSnapshot {
	taken := make([]criterionSnapshot, len(criteria))
	for index, known := range criteria {
		taken[index] = criterionSnapshot{known.Key, known.Label, known.Kind, known.Points, known.Filter, known.Signal, known.MaxPoints, known.DecayDays}
	}
	return taken
}

type Model struct {
	ID             string        `json:"id" db:"id,key"`
	Key            string        `json:"key" db:"key,fixed"`
	RecordType     string        `json:"record_type" db:"record_type,fixed"`
	Name           string        `json:"name" db:"name"`
	Description    *string       `json:"description" db:"description"`
	Primary        bool          `json:"is_primary" db:"is_primary"`
	Active         bool          `json:"is_active" db:"is_active"`
	Warm           int32         `json:"warm_from" db:"warm_from"`
	Hot            int32         `json:"hot_from" db:"hot_from"`
	Criteria       []Criterion   `json:"criteria"`
	RecalculatedAt *clock.Moment `json:"recalculated_at" db:"recalculated_at,fixed"`
	CreatedBy      *string       `json:"created_by" db:"created_by,fixed"`
	UpdatedBy      *string       `json:"updated_by" db:"updated_by"`
	CreatedAt      clock.Moment  `json:"created_at" db:"created_at,fixed"`
	UpdatedAt      clock.Moment  `json:"updated_at" db:"updated_at"`
}

type modelSnapshot struct {
	Key         string              `json:"key"`
	RecordType  string              `json:"record_type"`
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Primary     bool                `json:"is_primary"`
	Active      bool                `json:"is_active"`
	Warm        int32               `json:"warm_from"`
	Hot         int32               `json:"hot_from"`
	Criteria    []criterionSnapshot `json:"criteria"`
}

func (m *Model) snapshot() modelSnapshot {
	return modelSnapshot{m.Key, m.RecordType, m.Name, m.Description, m.Primary, m.Active, m.Warm, m.Hot, snapshots(m.Criteria)}
}

func (m *Model) summary() map[string]any {
	return map[string]any{"id": m.ID, "key": m.Key, "name": m.Name, "record_type": m.RecordType}
}

func (m *Model) bands() Bands { return Bands{m.Warm, m.Hot} }

func (m *Model) signals() []string {
	var known []string
	for _, criterion := range m.Criteria {
		if criterion.Signal != nil {
			known = append(known, string(*criterion.Signal))
		}
	}
	slices.Sort(known)
	return slices.Compact(known)
}

func (m *Model) since(now time.Time) *time.Time {
	longest := int32(0)
	for _, criterion := range m.Criteria {
		if criterion.Kind != behavior {
			continue
		}
		if criterion.DecayDays == nil {
			return nil
		}
		longest = max(longest, *criterion.DecayDays)
	}
	return new(now.AddDate(0, 0, -int(longest)))
}

type Contribution struct {
	CriterionID string `json:"criterion_id"`
	Key         string `json:"key"`
	Label       string `json:"label"`
	Kind        Kind   `json:"kind"`
	Points      int32  `json:"points"`
	Occurrences uint32 `json:"occurrences"`
}

type Score struct {
	ModelID      string         `json:"model_id"`
	ModelKey     string         `json:"model_key"`
	ModelName    string         `json:"model_name"`
	Primary      bool           `json:"is_primary"`
	Score        int32          `json:"score"`
	Band         Band           `json:"band"`
	Warm         int32          `json:"warm_from"`
	Hot          int32          `json:"hot_from"`
	Explanation  []Contribution `json:"explanation"`
	CalculatedAt *clock.Moment  `json:"calculated_at"`
}

func (m *Model) shown(stored *result) Score {
	shown := Score{
		ModelID: m.ID, ModelKey: m.Key, ModelName: m.Name, Primary: m.Primary, Band: m.bands().of(0), Warm: m.Warm, Hot: m.Hot, Explanation: []Contribution{},
	}
	if stored != nil {
		shown.Score, shown.Band, shown.Explanation = stored.score, stored.band, append(shown.Explanation, stored.explanation...)
		shown.CalculatedAt = &clock.Moment{Time: stored.at}
	}
	return shown
}

func primaryFirst(left, right Score) int {
	if left.Primary != right.Primary {
		if left.Primary {
			return -1
		}
		return 1
	}
	return cmp.Compare(left.ModelName, right.ModelName)
}

func tidy(written *string) *string {
	if written == nil {
		return nil
	}
	if text := strings.TrimSpace(*written); text != "" {
		return &text
	}
	return nil
}
