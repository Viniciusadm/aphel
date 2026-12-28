package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
)

func main() {
	if err := generate(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(source, packageName, target string) error {
	raw, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		return err
	}
	document["paths"] = map[string]any{}
	if raw, err = json.Marshal(document); err != nil {
		return err
	}
	spec, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		return err
	}
	configuration := codegen.Configuration{
		PackageName:   packageName,
		Generate:      codegen.GenerateOptions{Models: true},
		OutputOptions: codegen.OutputOptions{SkipPrune: true, NullableType: true},
	}
	configuration.Compatibility.AlwaysPrefixEnumValues = true
	code, err := codegen.Generate(spec, configuration.UpdateDefaults())
	if err != nil {
		return err
	}
	return os.WriteFile(target, []byte(code), 0o644)
}
