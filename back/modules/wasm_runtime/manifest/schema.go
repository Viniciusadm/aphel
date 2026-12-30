package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"aphel/payload"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

const schemaName = "https://aphel.invalid/schema.json"

type Schema map[string]any

func (s Schema) problem(wrong string) string {
	if s == nil {
		return ""
	}
	written, err := payload.Encode(s)
	if err != nil || s["type"] != "object" || len(written) > LongestSchema {
		return wrong
	}
	return ""
}

func (s Schema) Compile() (*jsonschema.Schema, error) {
	written, err := payload.Encode(map[string]any(s))
	if err != nil {
		return nil, err
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(written))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(schemaName, document); err != nil {
		return nil, err
	}
	return compiler.Compile(schemaName)
}

func (s Schema) Match(value any) error {
	compiled, err := s.Compile()
	if err != nil {
		return err
	}
	written, err := payload.Encode(value)
	if err != nil {
		return err
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(written))
	if err != nil {
		return err
	}
	var refused *jsonschema.ValidationError
	if err := compiled.Validate(document); errors.As(err, &refused) {
		return first(refused)
	}
	return nil
}

func (s Schema) valid(wrong string) string {
	if found := s.problem(wrong); found != "" || s == nil {
		return found
	}
	if _, err := s.Compile(); err != nil {
		return wrong
	}
	return ""
}

var (
	schemaShape = fmt.Sprintf("must be a JSON Schema whose type is `object`, at most %d bytes", LongestSchema)
	validSchema = fmt.Sprintf("must be a valid JSON Schema whose type is `object`, at most %d bytes", LongestSchema)
)

func first(refused *jsonschema.ValidationError) error {
	for len(refused.Causes) > 0 {
		refused = refused.Causes[0]
	}
	problem := refused.ErrorKind.LocalizedString(message.NewPrinter(language.English))
	if len(refused.InstanceLocation) == 0 {
		return errors.New(problem)
	}
	return fmt.Errorf("%s: %s", strings.Join(refused.InstanceLocation, "."), problem)
}
