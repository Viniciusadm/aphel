package query

import (
	"slices"

	"aphel/field"
	"aphel/record"
)

type Operator string

const (
	Eq             Operator = "eq"
	Neq            Operator = "neq"
	Contains       Operator = "contains"
	NotContains    Operator = "not_contains"
	StartsWith     Operator = "starts_with"
	Gt             Operator = "gt"
	Gte            Operator = "gte"
	Lt             Operator = "lt"
	Lte            Operator = "lte"
	Between        Operator = "between"
	In             Operator = "in"
	NotIn          Operator = "not_in"
	IsEmpty        Operator = "is_empty"
	IsNotEmpty     Operator = "is_not_empty"
	Today          Operator = "today"
	Yesterday      Operator = "yesterday"
	Tomorrow       Operator = "tomorrow"
	ThisWeek       Operator = "this_week"
	LastWeek       Operator = "last_week"
	NextWeek       Operator = "next_week"
	ThisMonth      Operator = "this_month"
	LastMonth      Operator = "last_month"
	NextMonth      Operator = "next_month"
	ThisYear       Operator = "this_year"
	WithinLastDays Operator = "within_last_days"
	WithinNextDays Operator = "within_next_days"
	OlderThanDays  Operator = "older_than_days"
	Anniversary    Operator = "anniversary"
	InSavedFilter  Operator = "in_saved_filter"
	InGroup        Operator = "in_group"
)

type Operand string

const (
	NoOperand  Operand = "none"
	OneOperand Operand = "single"
	PairOf     Operand = "pair"
	ListOf     Operand = "list"
	DaysOf     Operand = "days"
)

var operands = map[Operator]Operand{
	Eq: OneOperand, Neq: OneOperand, Contains: OneOperand, NotContains: OneOperand, StartsWith: OneOperand,
	Gt: OneOperand, Gte: OneOperand, Lt: OneOperand, Lte: OneOperand, InSavedFilter: OneOperand, InGroup: OneOperand,
	Between: PairOf, In: ListOf, NotIn: ListOf,
	IsEmpty: NoOperand, IsNotEmpty: NoOperand, Today: NoOperand, Yesterday: NoOperand, Tomorrow: NoOperand,
	ThisWeek: NoOperand, LastWeek: NoOperand, NextWeek: NoOperand,
	ThisMonth: NoOperand, LastMonth: NoOperand, NextMonth: NoOperand, ThisYear: NoOperand,
	WithinLastDays: DaysOf, WithinNextDays: DaysOf, OlderThanDays: DaysOf, Anniversary: DaysOf,
}

func (o Operator) Known() bool { return operands[o] != "" }

func (o Operator) Operand() Operand { return operands[o] }

var (
	presence   = []Operator{IsEmpty, IsNotEmpty}
	choosing   = []Operator{Eq, Neq, In, NotIn, IsEmpty, IsNotEmpty}
	belonging  = []Operator{In, NotIn, IsEmpty, IsNotEmpty}
	searching  = []Operator{Contains, NotContains, IsEmpty, IsNotEmpty}
	writing    = []Operator{Eq, Neq, Contains, NotContains, StartsWith, In, NotIn, IsEmpty, IsNotEmpty}
	comparing  = []Operator{Eq, Neq, Gt, Gte, Lt, Lte, Between, In, NotIn, IsEmpty, IsNotEmpty}
	scheduling = []Operator{
		Eq, Neq, Gt, Gte, Lt, Lte, Between, Today, Yesterday, Tomorrow, ThisWeek, LastWeek, NextWeek, ThisMonth,
		LastMonth, NextMonth, ThisYear, WithinLastDays, WithinNextDays, OlderThanDays, Anniversary, IsEmpty, IsNotEmpty,
	}
)

var operatorsOf = map[field.Type][]Operator{
	field.Text: writing, field.URL: writing, field.Email: writing, field.Phone: writing,
	field.LongText: searching, field.Document: searching,
	field.File: presence, field.Image: presence,
	field.Number: comparing, field.Currency: comparing,
	field.Date: scheduling, field.DateTime: scheduling,
	field.Select: choosing, field.User: choosing, field.Team: choosing, field.Record: choosing,
	field.MultiSelect: belonging, field.References: belonging,
	field.Checkbox: {Eq, Neq},
}

func Operators(registry *record.Registry, known *field.Definition) []Operator {
	operators := operatorsOf[known.Type]
	if grouped(registry, known) != nil {
		return append(slices.Clip(operators), InGroup)
	}
	return operators
}

func grouped(registry *record.Registry, known *field.Definition) *record.Entity {
	if known.Type != field.Record || known.Config.Target == "" {
		return nil
	}
	if target := registry.Find(known.Config.Target); target != nil && target.Grouped() {
		return target
	}
	return nil
}

func EveryOperator() []Operator {
	var every []Operator
	for _, kind := range field.Types {
		for _, operator := range operatorsOf[kind] {
			if !slices.Contains(every, operator) {
				every = append(every, operator)
			}
		}
	}
	return append(every, InGroup)
}
