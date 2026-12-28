package forms

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/fault"
	"aphel/payload"
)

const (
	largestSubmission = 64 << 10
	mostStored        = 1000
	mostError         = 500
	mostTrap          = 200
	longestEmail      = 254

	codePayload    = "lead_form_invalid_payload"
	codeTooLarge   = "lead_form_payload_too_large"
	codeSubmission = "lead_form_invalid_submission"
	reviseFields   = "revise os campos destacados"
)

var phoneShape = regexp.MustCompile(`^[0-9+\-() .]+$`)

func cut(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most])
}

func parsed(kind string, body []byte) (map[string]any, error) {
	if len(body) > largestSubmission {
		return nil, fault.New(fault.Validation, codeTooLarge, "o envio excede o tamanho máximo de 64 KB")
	}
	media, _, _ := strings.Cut(kind, ";")
	media = strings.ToLower(strings.TrimSpace(media))
	switch {
	case media == formMedia:
		return urlencoded(string(body)), nil
	case media == "" || media == "application/json" || media == "text/plain" || strings.HasSuffix(media, "+json"):
		values, err := objectOf(body)
		if err != nil || values == nil {
			return nil, fault.New(fault.Validation, codePayload, "o corpo precisa ser um objeto JSON")
		}
		return values, nil
	}
	return nil, fault.New(fault.Validation, codePayload, "tipo de conteúdo não suportado")
}

func objectOf(body []byte) (values map[string]any, err error) {
	reader := json.NewDecoder(bytes.NewReader(body))
	reader.UseNumber()
	if err := reader.Decode(&values); err != nil {
		return nil, err
	}
	if _, err := reader.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing characters")
	}
	for name, value := range values {
		if number, ok := value.(json.Number); ok {
			values[name] = plainNumber(number)
		}
	}
	return values, nil
}

func plainNumber(number json.Number) json.Number {
	if !strings.ContainsAny(number.String(), "eE") {
		return number
	}
	value, err := number.Float64()
	if err != nil {
		return number
	}
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return json.Number(text)
}

func urlencoded(body string) map[string]any {
	values := map[string]any{}
	for pair := range strings.SplitSeq(body, "&") {
		if pair != "" {
			name, value, _ := strings.Cut(pair, "=")
			values[unescaped(name)] = unescaped(value)
		}
	}
	return values
}

func unescaped(text string) string {
	var written strings.Builder
	for index := 0; index < len(text); index++ {
		if text[index] == '+' {
			written.WriteByte(' ')
			continue
		}
		if text[index] == '%' && index+2 < len(text) {
			if value, err := strconv.ParseUint(text[index+1:index+3], 16, 8); err == nil {
				written.WriteByte(byte(value))
				index += 2
				continue
			}
		}
		written.WriteByte(text[index])
	}
	return strings.ToValidUTF8(written.String(), "\uFFFD")
}

func trapped(values map[string]any) *string {
	switch value := values[honeypot].(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return new(cut(value, mostTrap))
	default:
		return new(cut(encoded(value), mostTrap))
	}
}

func encoded(value any) string {
	written, _ := payload.Encode(value)
	return string(written)
}

func rawText(value any) string {
	if flag, ok := value.(bool); ok {
		return strconv.FormatBool(flag)
	}
	return typed(value)
}

func accepts(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case json.Number:
		return value.String() == "1"
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "on", "true", "1", "yes", "sim":
			return true
		}
	}
	return false
}

func sanitized(text string, kind fieldKind) string {
	return strings.TrimSpace(strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) && (kind != areaField || letter != '\n') {
			return -1
		}
		return letter
	}, text))
}

func isEmail(text string) bool {
	local, domain, found := strings.Cut(text, "@")
	return found && len(text) <= longestEmail && local != "" && !strings.Contains(domain, "@") && strings.Contains(domain, ".") &&
		!strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") && !strings.ContainsFunc(text, unicode.IsSpace)
}

func isPhone(text string) bool {
	digits := 0
	for _, letter := range text {
		if letter >= '0' && letter <= '9' {
			digits++
		}
	}
	return digits >= 8 && digits <= 15 && phoneShape.MatchString(text)
}

func (f *formField) problem(text string) string {
	if utf8.RuneCountInString(text) > f.Kind.longest() {
		return "use no máximo " + strconv.Itoa(f.Kind.longest()) + " caracteres"
	}
	switch f.Kind {
	case emailField:
		if !isEmail(text) {
			return "informe um e-mail válido"
		}
	case phoneField:
		if !isPhone(text) {
			return "informe um telefone válido"
		}
	case selectField:
		for _, known := range f.Options {
			if known.Value == text {
				return ""
			}
		}
		return "escolha uma das opções"
	}
	return ""
}

func (d *definition) values(written map[string]any) (map[string]any, fault.Problems) {
	values := map[string]any{}
	var problems fault.Problems
	for index := range d.Fields {
		field := &d.Fields[index]
		if field.Kind == checkboxField {
			ticked := accepts(written[field.Key])
			if field.Required && !ticked {
				problems.Check(field.Key, "marque esta opção")
			}
			values[field.Key] = ticked
			continue
		}
		text := sanitized(rawText(written[field.Key]), field.Kind)
		if text == "" {
			if field.Required {
				problems.Check(field.Key, "campo obrigatório")
			}
			continue
		}
		if problem := field.problem(text); problem != "" {
			problems.Check(field.Key, problem)
			continue
		}
		values[field.Key] = text
	}
	return values, problems
}

func (d *definition) stored(written map[string]any) map[string]any {
	data := map[string]any{}
	for _, field := range d.Fields {
		value, given := written[field.Key]
		if !given {
			continue
		}
		switch known := value.(type) {
		case string:
			value = cut(known, mostStored)
		case map[string]any, []any:
			value = cut(encoded(known), mostStored)
		}
		data[field.Key] = value
	}
	return data
}

func shownText(value any) string {
	switch value {
	case true:
		return "sim"
	case false:
		return "não"
	}
	return typed(value)
}

func (f *form) title(template string, values map[string]any) string {
	var written strings.Builder
	for {
		before, after, opened := strings.Cut(template, "{{")
		name, rest, closed := strings.Cut(after, "}}")
		if !opened || !closed {
			written.WriteString(template)
			break
		}
		written.WriteString(before)
		if name = strings.TrimSpace(name); name == "form" {
			written.WriteString(f.Name)
		} else if value, given := values[name]; given {
			written.WriteString(shownText(value))
		}
		template = rest
	}
	title := strings.Join(strings.Fields(written.String()), " ")
	if title == "" {
		title = f.Name
	}
	return cut(title, 255)
}
