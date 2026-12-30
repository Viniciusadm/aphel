package query

import (
	"aphel/field"
	"aphel/payload"
	"aphel/period"

	"github.com/shopspring/decimal"
)

const (
	mostGroups       = 3
	mostMetrics      = 10
	defaultRows      = 500
	mostRows         = 1000
	CountMetric      = "count"
	invalidAggregate = "invalid aggregate query"
	ownerTeamLabel   = "Equipe do responsável"
)

type Function string

const (
	Count   Function = "count"
	Sum     Function = "sum"
	Average Function = "avg"
	Minimum Function = "min"
	Maximum Function = "max"
)

func (Function) Choices() []string { return []string{"count", "sum", "avg", "min", "max"} }

func (f Function) additive() bool { return f == Count || f == Sum }

type Unit string

const (
	InDays  Unit = "days"
	InHours Unit = "hours"
)

func (Unit) Choices() []string { return []string{"days", "hours"} }

func (u Unit) seconds() string {
	if u == InHours {
		return "3600"
	}
	return "86400"
}

type GroupBy struct {
	_           payload.Strict
	Field       string              `json:"field"`
	Granularity *period.Granularity `json:"granularity,omitempty"`
}

type Metric struct {
	_        payload.Strict
	Function Function `json:"fn"`
	Field    *string  `json:"field,omitempty"`
	To       *string  `json:"to,omitempty"`
	Unit     *Unit    `json:"unit,omitempty"`
}

func (m *Metric) unit() Unit {
	if m.Unit == nil {
		return InDays
	}
	return *m.Unit
}

func (m *Metric) Key() string {
	switch {
	case m.Field == nil:
		return string(m.Function)
	case m.To == nil:
		return string(m.Function) + ":" + *m.Field
	}
	return string(m.Function) + ":" + *m.Field + ".." + *m.To + ":" + string(m.unit())
}

type AggregatePeriod struct {
	_      payload.Strict
	Field  string  `json:"field"`
	Preset *string `json:"preset,omitempty"`
	From   *string `json:"from,omitempty"`
	To     *string `json:"to,omitempty"`
}

type Direction string

const (
	Ascending  Direction = "asc"
	Descending Direction = "desc"
)

func (Direction) Choices() []string { return []string{"asc", "desc"} }

type AggregateSort struct {
	_         payload.Strict
	Key       string    `json:"key"`
	Direction Direction `json:"direction,default"`
}

func (s *AggregateSort) Defaults() { s.Direction = Ascending }

type Aggregate struct {
	_        payload.Strict
	Type     string           `json:"record_type"`
	Filter   *Filter          `json:"filter,omitempty"`
	Groups   []GroupBy        `json:"group_by,default"`
	Metrics  *[]Metric        `json:"metrics,omitempty"`
	Compare  bool             `json:"compare_to_previous,default"`
	Period   *AggregatePeriod `json:"period,omitempty"`
	Sort     []AggregateSort  `json:"sort,default"`
	Limit    *uint32          `json:"limit,omitempty"`
	Archived *Archived        `json:"archived,omitempty"`
}

func (a *Aggregate) metrics() []Metric {
	if a.Metrics == nil {
		return []Metric{{Function: Count}}
	}
	return *a.Metrics
}

func (a *Aggregate) archived() Archived {
	if a.Archived == nil {
		return WithoutArchived
	}
	return *a.Archived
}

type GroupColumn struct {
	Key         string              `json:"key"`
	Label       string              `json:"label"`
	Type        field.Type          `json:"field_type"`
	Granularity *period.Granularity `json:"granularity"`
}

type MetricColumn struct {
	Key        string      `json:"key"`
	Function   Function    `json:"fn"`
	Field      *string     `json:"field"`
	FieldLabel *string     `json:"field_label"`
	FieldType  *field.Type `json:"field_type"`
	To         *string     `json:"to"`
	ToLabel    *string     `json:"to_label"`
	Unit       *Unit       `json:"unit"`
}

type GroupValue struct {
	Value *string `json:"value"`
	Label *string `json:"label"`
}

type Compared []*decimal.Decimal

func (c Compared) MarshalJSON() ([]byte, error) {
	if c == nil {
		return []byte("null"), nil
	}
	return payload.Encode([]*decimal.Decimal(c))
}

type Row struct {
	Groups   []GroupValue       `json:"groups"`
	Values   []*decimal.Decimal `json:"values"`
	Previous Compared           `json:"previous"`
}

type Totals struct {
	Values   []*decimal.Decimal `json:"values"`
	Previous Compared           `json:"previous"`
}

type Range struct {
	Field  string        `json:"field"`
	Preset period.Preset `json:"preset"`
	From   string        `json:"from"`
	To     string        `json:"to"`
}

type Aggregated struct {
	Type      string         `json:"record_type"`
	Timezone  string         `json:"timezone"`
	Groups    []GroupColumn  `json:"groups"`
	Metrics   []MetricColumn `json:"metrics"`
	Rows      []Row          `json:"rows"`
	Totals    Totals         `json:"totals"`
	Period    *Range         `json:"period"`
	Previous  *Range         `json:"previous_period"`
	Truncated bool           `json:"truncated"`
}

func (a *Aggregated) Total(key string) *decimal.Decimal { return a.among(a.Totals.Values, key) }

func (a *Aggregated) PreviousTotal(key string) *decimal.Decimal {
	return a.among(a.Totals.Previous, key)
}

func (a *Aggregated) among(values []*decimal.Decimal, key string) *decimal.Decimal {
	for index := range a.Metrics {
		if a.Metrics[index].Key == key && index < len(values) {
			return values[index]
		}
	}
	return nil
}
