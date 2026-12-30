package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const minuteNeeded = 25 * time.Second

var errUnknownVariable = errors.New("unknown variable")

type Scenario struct {
	Name  string `json:"name"`
	Steps []Step `json:"steps"`
}

type Step struct {
	Name    string            `json:"name"`
	As      string            `json:"as"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
	Text    string            `json:"text"`
	Package string            `json:"package"`
	Expect  int               `json:"expect"`
	Save    map[string]string `json:"save"`
	Worker  bool              `json:"worker"`
	SQL     string            `json:"sql"`
	Answers json.RawMessage   `json:"answers"`
	Load    *Load             `json:"load"`
}

func loadScenario(path string) (Scenario, error) {
	var scenario Scenario
	raw, err := os.ReadFile(path)
	if err != nil {
		return scenario, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&scenario); err != nil {
		return scenario, fmt.Errorf("%s: %w", path, err)
	}
	for index, step := range scenario.Steps {
		if step.sent() && (step.Method == "" || step.Path == "" || step.Expect == 0) {
			return scenario, fmt.Errorf("%s: step %d needs method, path and expect", path, index+1)
		}
	}
	return scenario, nil
}

func (s Step) untilFreshMinute(now time.Time) time.Duration {
	left := now.Truncate(time.Minute).Add(time.Minute).Sub(now)
	if !strings.Contains(s.SQL, "DELETE FROM rate_limit_counters") || left > minuteNeeded {
		return 0
	}
	return left
}

func (s Step) sent() bool { return !s.Worker && s.SQL == "" && s.Answers == nil }

func (s Step) title() string {
	switch {
	case s.Name != "":
		return s.Name
	case s.Worker:
		return "worker"
	case s.SQL != "":
		return "sql"
	case s.Answers != nil:
		return "answers"
	}
	return s.Method + " " + s.Path
}

func expand(text string, variables map[string]string) (string, error) {
	var output strings.Builder
	for {
		before, rest, found := strings.Cut(text, "{{")
		output.WriteString(before)
		if !found {
			return output.String(), nil
		}
		name, after, closed := strings.Cut(rest, "}}")
		value, known := variables[name]
		if encoded, computed := strings.CutPrefix(name, "base64:"); computed {
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			value, known = string(decoded), err == nil
		}
		if secret, computed := strings.CutPrefix(name, "totp:"); computed {
			value, known = authenticatorCode(secret, variables)
		}
		if days, computed := strings.CutPrefix(name, "date:"); computed {
			ahead, err := strconv.Atoi(days)
			value, known = time.Now().UTC().AddDate(0, 0, ahead).Format(time.DateOnly), err == nil
		}
		if !closed || !known {
			return "", fmt.Errorf("%w %q", errUnknownVariable, name)
		}
		output.WriteString(value)
		text = after
	}
}

func lookup(document any, path string) (string, error) {
	path, parameter, inLink := strings.Cut(path, "?")
	current := document
	for part := range strings.SplitSeq(path, ".") {
		switch value := current.(type) {
		case map[string]any:
			current = value[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index >= len(value) {
				return "", fmt.Errorf("%s: no item %q", path, part)
			}
			current = value[index]
		default:
			return "", fmt.Errorf("%s: nothing at %q", path, part)
		}
	}
	switch value := current.(type) {
	case string:
		if inLink {
			return linkParameter(value, parameter)
		}
		return value, nil
	case json.Number:
		return value.String(), nil
	}
	return "", fmt.Errorf("%s: not a text or number", path)
}
