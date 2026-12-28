package pdftext

import (
	"io"
	"math"
	"strings"

	"github.com/ledongthuc/pdf"
)

const deepestForm = 16

type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) times(other matrix) matrix {
	return matrix{
		m[0]*other[0] + m[1]*other[2], m[0]*other[1] + m[1]*other[3],
		m[2]*other[0] + m[3]*other[2], m[2]*other[1] + m[3]*other[3],
		m[4]*other[0] + m[5]*other[2] + other[4], m[4]*other[1] + m[5]*other[3] + other[5],
	}
}

func moved(x, y float64) matrix { return matrix{1, 0, 0, 1, x, y} }

type state struct {
	font               *font
	size, scale        float64
	character, word    float64
	leading, rise      float64
	text, line, canvas matrix
}

type page struct {
	written strings.Builder
	end, y  float64
	started bool
	height  float64
	fonts   map[string]*font
}

func (p *page) read(content []byte, resources pdf.Value, depth int) {
	current := state{size: math.NaN(), scale: 1, text: identity, line: identity, canvas: identity}
	var saved []state
	operations(content, func(operator string, operands []any) {
		switch operator {
		case "q":
			saved = append(saved, current)
		case "Q":
			if last := len(saved) - 1; last >= 0 {
				line := current.line
				current, saved = saved[last], saved[:last]
				current.line = line
			}
		case "cm":
			if applied, valid := matrixOf(operands); valid {
				current.canvas = applied.times(current.canvas)
			}
		case "Tf":
			if len(operands) == 2 {
				chosen, _ := operands[0].(name)
				current.font, current.size = p.font(resources, string(chosen)), numberAt(operands, 1)
			}
		case "Do":
			if len(operands) == 1 && depth < deepestForm {
				chosen, _ := operands[0].(name)
				p.form(resources, string(chosen), depth)
			}
		default:
			p.show(&current, operator, operands)
		}
	})
}

func (p *page) form(resources pdf.Value, chosen string, depth int) {
	form := resources.Key("XObject").Key(chosen)
	if form.Kind() != pdf.Stream || form.Key("Subtype").Name() != "Form" {
		return
	}
	if own := form.Key("Resources"); own.Kind() == pdf.Dict {
		resources = own
	}
	if content, err := io.ReadAll(form.Reader()); err == nil {
		p.read(content, resources, depth+1)
	}
}

func (p *page) font(resources pdf.Value, chosen string) *font {
	dictionary := resources.Key("Font").Key(chosen)
	key := chosen + dictionary.String()
	if p.fonts[key] == nil {
		p.fonts[key] = fontOf(dictionary)
	}
	return p.fonts[key]
}

func numberAt(operands []any, index int) float64 {
	if index >= len(operands) {
		return 0
	}
	found, _ := operands[index].(float64)
	return found
}

func matrixOf(operands []any) (made matrix, valid bool) {
	if len(operands) != len(made) {
		return made, false
	}
	for index := range made {
		made[index] = numberAt(operands, index)
	}
	return made, true
}

func (s *state) advance(x, y float64) {
	s.line = moved(x, y).times(s.line)
	s.text = s.line
}

func (p *page) show(current *state, operator string, operands []any) {
	switch operator {
	case "BT", "ET":
		current.text, current.line = identity, identity
	case "Tc":
		current.character = numberAt(operands, 0)
	case "Tw":
		current.word = numberAt(operands, 0)
	case "Tz":
		current.scale = numberAt(operands, 0) / 100
	case "TL":
		current.leading = numberAt(operands, 0)
	case "Ts":
		current.rise = numberAt(operands, 0)
	case "Tm":
		if placed, valid := matrixOf(operands); valid {
			current.text, current.line = placed, placed
		}
	case "Td":
		current.advance(numberAt(operands, 0), numberAt(operands, 1))
	case "TD":
		current.leading = -numberAt(operands, 1)
		current.advance(numberAt(operands, 0), numberAt(operands, 1))
	case "T*":
		current.advance(0, -current.leading)
	case "Tj", "TJ":
		p.write(current, operands)
	case "'":
		current.advance(0, -current.leading)
		p.write(current, operands)
	case "\"":
		if len(operands) == 3 {
			current.word, current.character = numberAt(operands, 0), numberAt(operands, 1)
			current.advance(0, -current.leading)
			p.write(current, operands[2:])
		}
	}
}

func (p *page) write(current *state, operands []any) {
	if len(operands) == 0 || current.font == nil {
		return
	}
	items, several := operands[0].([]any)
	if !several {
		items = operands[:1]
	}
	for _, item := range items {
		switch item := item.(type) {
		case literal:
			p.started = true
			current.font.codes(string(item), func(code int, single bool) { p.character(current, code, single) })
		case float64:
			current.text = moved(-current.scale*item/1000*current.size, 0).times(current.text)
		}
	}
}

func (p *page) character(current *state, code int, single bool) {
	width, spacing := current.font.width(code)/1000, current.character
	if single && code == ' ' {
		spacing += current.word
	}
	placed := matrix{current.scale, 0, 0, 1, 0, current.rise}.times(current.text.times(current.canvas))
	across := current.size * (placed[0] + placed[2])
	size := math.Sqrt(across * current.size * (placed[1] + placed[3]))
	x, y := placed[4], p.height-placed[5]
	if p.started {
		if math.Abs(y-p.y) > size*1.5 {
			p.written.WriteByte('\n')
		}
		if x < p.end && math.Abs(y-p.y) > size*0.5 {
			p.written.WriteByte('\n')
		}
		if x > p.end+size*0.1 {
			p.written.WriteByte(' ')
		}
	}
	p.written.WriteString(current.font.decode(code))
	p.started, p.y, p.end = false, y, x+width*size
	current.text = moved(current.scale*(width*current.size+spacing), 0).times(current.text)
}
