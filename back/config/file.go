package config

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	assignment = regexp.MustCompile(`^(?:export\s+)?([A-Za-z_][A-Za-z0-9_.]*)\s*=\s*(.*)$`)
	reference  = regexp.MustCompile(`\\.|\$\{[A-Za-z_][A-Za-z0-9_]*\}|\$[A-Za-z_][A-Za-z0-9_]*`)
)

func LoadFile() (string, error) {
	folder, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		path := filepath.Join(folder, ".env")
		if content, err := os.ReadFile(path); err == nil {
			return path, apply(string(content))
		}
		if parent := filepath.Dir(folder); parent != folder {
			folder = parent
			continue
		}
		return "", fs.ErrNotExist
	}
}

func apply(content string) error {
	for number, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		found := assignment.FindStringSubmatch(line)
		if found == nil {
			return fmt.Errorf("line %d is not a NAME=value assignment", number+1)
		}
		if _, set := os.LookupEnv(found[1]); set {
			continue
		}
		value, closed := interpret(found[2])
		if !closed {
			return fmt.Errorf("line %d has an unfinished quote", number+1)
		}
		if err := os.Setenv(found[1], value); err != nil {
			return err
		}
	}
	return nil
}

func interpret(written string) (value string, closed bool) {
	if rest, quoted := strings.CutPrefix(written, "'"); quoted {
		value, _, closed = strings.Cut(rest, "'")
		return value, closed
	}
	if rest, quoted := strings.CutPrefix(written, `"`); quoted {
		for index := 0; index < len(rest); index++ {
			switch rest[index] {
			case '\\':
				index++
			case '"':
				return expand(rest[:index]), true
			}
		}
		return "", false
	}
	if strings.HasPrefix(written, "#") {
		return "", true
	}
	written, _, _ = strings.Cut(written, " #")
	return expand(strings.TrimSpace(written)), true
}

func expand(text string) string {
	return reference.ReplaceAllStringFunc(text, func(found string) string {
		if escaped, ok := strings.CutPrefix(found, `\`); ok {
			if escaped == "n" {
				return "\n"
			}
			return escaped
		}
		return os.Getenv(strings.Trim(found, "${}"))
	})
}
