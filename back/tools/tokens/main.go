package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const source = "modules/wasm_runtime/manifest/tokens.json"

type token struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Group    string  `json:"group"`
	Light    string  `json:"light"`
	Dark     *string `json:"dark"`
	OrgLight string  `json:"org_light"`
	OrgDark  string  `json:"org_dark"`
}

func main() {
	check := flag.Bool("check", false, "fail when a generated file is outdated instead of writing it")
	root := flag.String("root", "../..", "root of the repository")
	flag.Parse()
	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, check bool) error {
	content, err := os.ReadFile(filepath.Join("..", source))
	if err != nil {
		return err
	}
	var file struct {
		Tokens []token `json:"tokens"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, known := range file.Tokens {
		if seen[known.Name] {
			return fmt.Errorf("duplicate token %s", known.Name)
		}
		seen[known.Name] = true
	}
	for path, wanted := range map[string]string{
		"web/src/sdk/tokens.css":          stylesheet(file.Tokens),
		"web/src/sdk/tokens.generated.ts": definitions(file.Tokens),
		"docs/ui/tokens.md":               reference(file.Tokens),
	} {
		path = filepath.Join(root, path)
		if current, err := os.ReadFile(path); err == nil && string(current) == wanted {
			continue
		}
		if check {
			return fmt.Errorf("%s is outdated; run `go run ./tokens` in back/tools", path)
		}
		if err := os.WriteFile(path, []byte(wanted), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func customizable(value, property string) string {
	if property == "" {
		return value
	}
	return fmt.Sprintf("var(--%s, %s)", property, value)
}

func stylesheet(tokens []token) string {
	var light, dark strings.Builder
	for _, known := range tokens {
		fmt.Fprintf(&light, "  --%s: %s;\n", known.Name, customizable(known.Light, known.OrgLight))
		if known.Dark != nil {
			fmt.Fprintf(&dark, "  --%s: %s;\n", known.Name, customizable(*known.Dark, known.OrgDark))
		}
	}
	return ":root {\n  color-scheme: light;\n" + light.String() + "}\n\n[data-theme='dark'] {\n  color-scheme: dark;\n" + dark.String() + "}\n"
}

const types = `export type TokenKind = 'color' | 'length' | 'shadow' | 'duration' | 'font'

export type TokenGroup = 'color' | 'shape' | 'size' | 'depth' | 'type' | 'motion'

export interface TokenDefinition {
  name: string
  kind: TokenKind
  group: TokenGroup
  light: string
  dark?: string
}

export const TOKENS: readonly TokenDefinition[] = [
`

func definitions(tokens []token) string {
	var written strings.Builder
	written.WriteString(types)
	for _, known := range tokens {
		fmt.Fprintf(&written, "  { name: %s, kind: %s, group: %s, light: %s", quoted(known.Name), quoted(known.Kind), quoted(known.Group), quoted(known.Light))
		if known.Dark != nil {
			fmt.Fprintf(&written, ", dark: %s", quoted(*known.Dark))
		}
		written.WriteString(" },\n")
	}
	return written.String() + "]\n"
}

func quoted(value string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
}

func reference(tokens []token) string {
	var written strings.Builder
	written.WriteString("# Design tokens\n\nGenerated from `back/modules/wasm_runtime/manifest/tokens.json` by `make tokens`. Do not edit by hand.\n\n" +
		"| Token | Group | Kind | Default | Dark |\n| --- | --- | --- | --- | --- |\n")
	for _, known := range tokens {
		dark := "same"
		if known.Dark != nil {
			dark = "`" + customizable(*known.Dark, known.OrgDark) + "`"
		}
		fmt.Fprintf(&written, "| `--%s` | %s | %s | `%s` | %s |\n", known.Name, known.Group, known.Kind, customizable(known.Light, known.OrgLight), dark)
	}
	return written.String()
}
