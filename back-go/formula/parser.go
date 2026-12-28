package formula

import (
	"strings"
	"unicode/utf8"

	"aphel/field"
)

const (
	deepest       = 32
	mostNodes     = 400
	mostArguments = 20

	notPower    = 3
	negatePower = 7
)

var powers = map[string]int{
	"or": 1, "and": 2, "=": 4, "!=": 4, "<": 4, "<=": 4, ">": 4, ">=": 4, "+": 5, "-": 5, "*": 6, "/": 6,
}

type parser struct {
	tokens   []token
	position int
	nodes    int
}

func Parse(source string) (*Expression, *Error) {
	if length := utf8.RuneCountInString(source); length > field.LongestFormula {
		return nil, span{field.LongestFormula, length}.fail(codeTooLong, "the expression must have at most %d characters", field.LongestFormula)
	}
	if strings.TrimSpace(source) == "" {
		return nil, span{}.fail(codeEmpty, "the expression is empty")
	}
	tokens, err := tokenize(source)
	if err != nil {
		return nil, err
	}
	reading := &parser{tokens: tokens}
	expression, err := reading.expression(0, 0)
	if err != nil {
		return nil, err
	}
	if left := reading.peek(); left.kind != endToken {
		return nil, unexpected(left)
	}
	return expression, nil
}

func unexpected(found *token) *Error {
	if found.kind == endToken {
		return found.at.fail(codeUnexpectedEnd, "the expression ended unexpectedly")
	}
	return found.at.fail(codeUnexpectedToken, "unexpected %s", found.describe())
}

func (p *parser) peek() *token { return &p.tokens[p.position] }

func (p *parser) advance() *token {
	current := p.peek()
	p.position = min(p.position+1, len(p.tokens)-1)
	return current
}

func (p *parser) expect(symbol string) (*token, *Error) {
	if found := p.peek(); !found.is(symbol) {
		return nil, unexpected(found)
	}
	return p.advance(), nil
}

func (p *parser) node(built Expression) (*Expression, *Error) {
	if p.nodes++; p.nodes > mostNodes {
		return nil, built.at.fail(codeTooComplex, "the expression must have at most %d elements", mostNodes)
	}
	return &built, nil
}

func (p *parser) expression(least, depth int) (*Expression, *Error) {
	if depth > deepest {
		return nil, p.peek().at.fail(codeTooComplex, "the expression must nest at most %d levels", deepest)
	}
	left, err := p.prefix(depth)
	if err != nil {
		return nil, err
	}
	for {
		symbol := p.peek()
		power := powers[symbol.text]
		if symbol.kind != symbolToken || power <= least {
			return left, nil
		}
		p.advance()
		right, err := p.expression(power, depth+1)
		if err != nil {
			return nil, err
		}
		left, err = p.node(Expression{operation: binary, name: symbol.text, operands: []*Expression{left, right}, at: left.at.join(right.at)})
		if err != nil {
			return nil, err
		}
	}
}

func (p *parser) prefix(depth int) (*Expression, *Error) {
	found := p.advance()
	switch {
	case found.kind == numberToken || found.kind == textToken:
		return p.node(Expression{value: found.value, at: found.at})
	case found.kind == nameToken:
		return p.named(found, depth)
	case found.is("true") || found.is("false"):
		return p.node(Expression{value: found.text == "true", at: found.at})
	case found.is("null"):
		return p.node(Expression{at: found.at})
	case found.is("-"):
		return p.unary(found, negate, negatePower, depth)
	case found.is("not"):
		return p.unary(found, not, notPower, depth)
	case found.is("("):
		inner, err := p.expression(0, depth+1)
		if err != nil {
			return nil, err
		}
		closing, err := p.expect(")")
		if err != nil {
			return nil, err
		}
		inner.at = found.at.join(closing.at)
		return inner, nil
	}
	return nil, unexpected(found)
}

func (p *parser) unary(symbol *token, operation operation, power, depth int) (*Expression, *Error) {
	operand, err := p.expression(power, depth+1)
	if err != nil {
		return nil, err
	}
	return p.node(Expression{operation: operation, operands: []*Expression{operand}, at: symbol.at.join(operand.at)})
}

func (p *parser) named(name *token, depth int) (*Expression, *Error) {
	switch following := p.peek(); {
	case following.is("("):
		p.advance()
		arguments, err := p.arguments(depth)
		if err != nil {
			return nil, err
		}
		closing, err := p.expect(")")
		if err != nil {
			return nil, err
		}
		return p.node(Expression{operation: call, name: strings.ToLower(name.text), operands: arguments, at: name.at.join(closing.at)})
	case following.is("."):
		p.advance()
		member := p.advance()
		if member.kind != nameToken {
			return nil, unexpected(member)
		}
		return p.node(Expression{operation: relatedValue, name: name.text, field: member.text, at: name.at.join(member.at)})
	}
	return p.node(Expression{operation: fieldValue, name: name.text, at: name.at})
}

func (p *parser) arguments(depth int) ([]*Expression, *Error) {
	var arguments []*Expression
	if p.peek().is(")") {
		return nil, nil
	}
	for {
		if len(arguments) == mostArguments {
			return nil, p.peek().at.fail(codeTooComplex, "a function accepts at most %d arguments", mostArguments)
		}
		argument, err := p.expression(0, depth+1)
		if err != nil {
			return nil, err
		}
		arguments = append(arguments, argument)
		if !p.peek().is(",") {
			return arguments, nil
		}
		p.advance()
	}
}
