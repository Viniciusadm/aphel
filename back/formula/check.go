package formula

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

type Names interface {
	Field(key string) (kind Kind, typeName string, known bool)
	Relation(key string) (known bool)
	RelatedField(relation, key string) (known bool)
}

type Compiled struct {
	Expression *Expression
	Kind       Kind
	Fields     map[string]bool
	Aggregates map[Aggregate]bool
	UsesToday  bool
}

func Compile(source string, names Names) (*Compiled, []*Error) {
	expression, err := Parse(source)
	if err != nil {
		return nil, []*Error{err}
	}
	checking := &checker{names: names, compiled: &Compiled{Expression: expression, Fields: map[string]bool{}, Aggregates: map[Aggregate]bool{}}}
	checking.compiled.Kind, _ = checking.check(expression)
	if len(checking.errors) > 0 {
		return nil, checking.errors
	}
	return checking.compiled, nil
}

type checker struct {
	names    Names
	compiled *Compiled
	errors   []*Error
}

func (c *checker) fail(at span, code, message string, arguments ...any) (Kind, bool) {
	c.errors = append(c.errors, at.fail(code, message, arguments...))
	return Null, false
}

func (c *checker) expect(expression *Expression, expected Kind) bool {
	kind, ok := c.check(expression)
	if ok && kind != Null && kind != expected {
		_, ok = c.fail(expression.at, codeTypeMismatch, "expected %s but found %s", expected, kind)
	}
	return ok
}

func (c *checker) check(expression *Expression) (Kind, bool) {
	switch expression.operation {
	case literal:
		return KindOf(expression.value), true
	case fieldValue:
		return c.field(expression)
	case relatedValue:
		return c.fail(expression.at, codeOutsideAggregate, "%s.… can only be used inside count, sum, avg, min or max", expression.name)
	case negate:
		return Number, c.expect(expression.operands[0], Number)
	case not:
		return Boolean, c.expect(expression.operands[0], Boolean)
	case binary:
		return c.binary(expression)
	}
	return c.call(expression)
}

func (c *checker) field(expression *Expression) (Kind, bool) {
	kind, typeName, known := c.names.Field(expression.name)
	if !known {
		return c.fail(expression.at, codeUnknownField, "unknown field %s", expression.name)
	}
	if kind == Null {
		return c.fail(expression.at, codeUnsupportedField, "%s fields such as %s cannot be used in formulas", typeName, expression.name)
	}
	c.compiled.Fields[expression.name] = true
	return kind, true
}

func (c *checker) binary(expression *Expression) (Kind, bool) {
	left, soundLeft := c.check(expression.operands[0])
	right, soundRight := c.check(expression.operands[1])
	if !soundLeft || !soundRight {
		return Null, false
	}
	if expression.name == "+" && (left == Text || right == Text) {
		return c.fail(expression.at, codeTypeMismatch, "use concat(...) to join texts")
	}
	if kind, ok := combine(expression.name, left, right); ok {
		return kind, true
	}
	return c.fail(expression.at, codeTypeMismatch, "%s cannot combine %s and %s", expression.name, left, right)
}

func combine(operator string, left, right Kind) (Kind, bool) {
	may := func(kind, expected Kind) bool { return kind == Null || kind == expected }
	numbers := may(left, Number) && may(right, Number)
	switch operator {
	case "and", "or":
		return Boolean, may(left, Boolean) && may(right, Boolean)
	case "=", "!=":
		return Boolean, left == Null || right == Null || left == right
	case "<", "<=", ">", ">=":
		return Boolean, left != Boolean && right != Boolean && (left == Null || right == Null || left == right)
	case "+":
		if left == Date && may(right, Number) || right == Date && may(left, Number) {
			return Date, true
		}
	case "-":
		if left == Date && right == Date {
			return Number, true
		}
		if left == Date && may(right, Number) {
			return Date, true
		}
	}
	return Number, numbers
}

type signature struct {
	least, most int
	accepts     []Kind
	returns     Kind
	today       bool
}

const unlimited = -1

var signatures = map[string]signature{
	"today":        {0, 0, nil, Date, true},
	"days_between": {2, 2, []Kind{Date, Date}, Number, false},
	"days_until":   {1, 1, []Kind{Date}, Number, true},
	"days_since":   {1, 1, []Kind{Date}, Number, true},
	"add_days":     {2, 2, []Kind{Date, Number}, Date, false},
	"upper":        {1, 1, []Kind{Text}, Text, false},
	"lower":        {1, 1, []Kind{Text}, Text, false},
	"len":          {1, 1, []Kind{Text}, Number, false},
	"round":        {1, 2, []Kind{Number, Number}, Number, false},
	"abs":          {1, 1, []Kind{Number}, Number, false},
	"floor":        {1, 1, []Kind{Number}, Number, false},
	"ceil":         {1, 1, []Kind{Number}, Number, false},
	"if":           {3, 3, nil, Null, false},
	"coalesce":     {1, unlimited, nil, Null, false},
	"is_empty":     {1, 1, nil, Boolean, false},
	"concat":       {1, unlimited, nil, Text, false},
	"min":          {0, unlimited, nil, Null, false},
	"max":          {0, unlimited, nil, Null, false},
}

func (c *checker) arity(expression *Expression, least, most int) bool {
	count := len(expression.operands)
	if count >= least && (most == unlimited || count <= most) {
		return true
	}
	expected := fmt.Sprintf("%d to %d", least, most)
	if least == most {
		expected = strconv.Itoa(least)
	} else if most == unlimited {
		expected = "at least " + strconv.Itoa(least)
	}
	c.fail(expression.at, codeWrongArguments, "%s expects %s arguments but received %d", expression.name, expected, count)
	return false
}

func (c *checker) call(expression *Expression) (Kind, bool) {
	name, arguments := expression.name, expression.operands
	if !known(name) {
		return c.fail(expression.at, codeUnknownFunction, "unknown function %s", name)
	}
	if isAggregate(name, len(arguments)) {
		return c.aggregate(expression)
	}
	declared := signatures[name]
	if !c.arity(expression, declared.least, declared.most) {
		return Null, false
	}
	if name == "if" {
		return c.branches(expression)
	}
	if declared.accepts == nil && len(arguments) > 0 {
		kinds, sound := c.kinds(arguments)
		if !sound || declared.returns != Null {
			return declared.returns, sound
		}
		kind, sound := c.unify(expression, kinds)
		if sound && name != "coalesce" && (kind == Text || kind == Boolean) {
			return c.fail(expression.at, codeTypeMismatch, "%s works with numbers or dates, not %s", name, kind)
		}
		return kind, sound
	}
	sound := true
	for index, argument := range arguments {
		sound = c.expect(argument, declared.accepts[index]) && sound
	}
	if sound && declared.today {
		c.compiled.UsesToday = true
	}
	return declared.returns, sound
}

func (c *checker) kinds(arguments []*Expression) (kinds []Kind, sound bool) {
	sound = true
	for _, argument := range arguments {
		kind, ok := c.check(argument)
		kinds, sound = append(kinds, kind), sound && ok
	}
	return kinds, sound
}

func (c *checker) branches(expression *Expression) (Kind, bool) {
	condition := c.expect(expression.operands[0], Boolean)
	kinds, sound := c.kinds(expression.operands[1:])
	if !condition || !sound {
		return Null, false
	}
	return c.unify(expression, kinds)
}

func (c *checker) unify(expression *Expression, kinds []Kind) (result Kind, sound bool) {
	for _, kind := range kinds {
		if kind == Null || kind == result {
			continue
		}
		if result != Null {
			return c.fail(expression.at, codeTypeMismatch, "%s mixes %s and %s", expression.name, result, kind)
		}
		result = kind
	}
	return result, true
}

func (c *checker) aggregate(expression *Expression) (Kind, bool) {
	name := expression.name
	if !c.arity(expression, 1, 1) {
		return Null, false
	}
	argument := expression.operands[0]
	counts := name == "count"
	if argument.operation != relatedValue && (argument.operation != fieldValue || !counts) {
		expected := "a related field such as sum(items.total)"
		if counts {
			expected = "a relation such as count(items)"
		}
		return c.fail(argument.at, codeWrongArguments, "%s expects %s", name, expected)
	}
	if !c.names.Relation(argument.name) {
		return c.fail(argument.at, codeUnknownRelation, "unknown relation %s", argument.name)
	}
	if argument.field != "" && !c.names.RelatedField(argument.name, argument.field) {
		return c.fail(argument.at, codeUnknownField, "%s has no numeric field %s", argument.name, argument.field)
	}
	c.compiled.Aggregates[aggregateOf(expression)] = true
	return Number, true
}

func aggregateOf(expression *Expression) Aggregate {
	argument := expression.operands[0]
	aggregate := Aggregate{Function: expression.name, Relation: argument.name}
	if expression.name != "count" {
		aggregate.Field = argument.field
	}
	return aggregate
}

var aggregateOrder = []string{"count", "sum", "avg", "min", "max"}

func (c *Compiled) SortedAggregates() []Aggregate {
	return slices.SortedFunc(maps.Keys(c.Aggregates), func(a, b Aggregate) int {
		return cmp.Or(cmp.Compare(slices.Index(aggregateOrder, a.Function), slices.Index(aggregateOrder, b.Function)), cmp.Compare(a.Relation, b.Relation), cmp.Compare(a.Field, b.Field))
	})
}

func (c *Compiled) SortedFields() []string {
	return slices.AppendSeq([]string{}, slices.Values(slices.Sorted(maps.Keys(c.Fields))))
}
