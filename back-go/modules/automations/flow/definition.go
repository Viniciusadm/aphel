package flow

import (
	"encoding/json"

	"aphel/payload"
	"aphel/query"
)

type Kind string

const (
	Condition Kind = "condition"
	Branch    Kind = "branch"
	Action    Kind = "action"
	Wait      Kind = "wait"
	WaitUntil Kind = "wait_until"
)

func (Kind) Choices() []string {
	return []string{string(Condition), string(Branch), string(Action), string(Wait), string(WaitUntil)}
}

type Options struct {
	payload.Strict
	OnPause   bool `json:"cancel_waiting_on_pause,default"`
	OnPublish bool `json:"cancel_waiting_on_publish,default"`
}

func (o *Options) Defaults() { o.OnPause = true }

type Case struct {
	Key    string       `json:"key"`
	Label  *string      `json:"label,omitempty"`
	Filter query.Filter `json:"filter"`
	Next   *string      `json:"next,omitempty"`
}

type Step struct {
	ID          string
	Label       *string
	Kind        Kind
	Filter      *query.Filter
	Next        *string
	Cases       []Case
	Default     *string
	Action      string
	Config      any
	Duration    *string
	UntilField  *string
	Offset      *string
	Recheck     *query.Filter
	Timeout     string
	TimeoutNext *string
}

type Definition struct {
	Start   *string  `json:"start,omitempty"`
	Steps   []Step   `json:"steps,default"`
	Options *Options `json:"options,omitempty"`
}

func Parse(written any) (*Definition, error) {
	type AutomationDefinition Definition
	var parsed AutomationDefinition
	if err := payload.Convert(written, &parsed); err != nil {
		return nil, err
	}
	return (*Definition)(&parsed), nil
}

func (d *Definition) UnmarshalJSON(written []byte) error {
	parsed, err := Parse(json.RawMessage(written))
	if err == nil {
		*d = *parsed
	}
	return err
}

func (s *Step) Accept(content any) error {
	type StepSpec struct {
		ID    string  `json:"id"`
		Label *string `json:"label,omitempty"`
		Body  payload.Rest
	}
	var head StepSpec
	if err := payload.Convert(content, &head); err != nil {
		return err
	}
	if head.Body == nil {
		head.Body = payload.Rest{}
	}
	var body struct {
		Kind Kind `json:"type"`
	}
	if err := payload.Convert(head.Body, &body); err != nil {
		return err
	}
	*s = Step{ID: head.ID, Label: head.Label, Kind: body.Kind}
	return s.read(head.Body)
}

func (s *Step) read(body payload.Rest) error {
	switch s.Kind {
	case Condition:
		return s.condition(body)
	case Branch:
		return s.branch(body)
	case Action:
		return s.action(body)
	case Wait:
		return s.wait(body)
	}
	return s.waitUntil(body)
}

func (s *Step) condition(body payload.Rest) error {
	var read struct {
		Filter query.Filter `json:"filter"`
		Next   *string      `json:"next"`
	}
	err := payload.Convert(body, &read)
	s.Filter, s.Next = &read.Filter, read.Next
	return err
}

func (s *Step) branch(body payload.Rest) error {
	type BranchCase Case
	var read struct {
		Cases   []BranchCase `json:"cases"`
		Default *string      `json:"default"`
	}
	err := payload.Convert(body, &read)
	s.Cases, s.Default = make([]Case, len(read.Cases)), read.Default
	for index, known := range read.Cases {
		s.Cases[index] = Case(known)
	}
	return err
}

func (s *Step) action(body payload.Rest) error {
	var read struct {
		Action string  `json:"action"`
		Config any     `json:"config,default"`
		Next   *string `json:"next"`
	}
	err := payload.Convert(body, &read)
	s.Action, s.Config, s.Next = read.Action, read.Config, read.Next
	return err
}

func (s *Step) wait(body payload.Rest) error {
	var read struct {
		Duration   *string       `json:"duration"`
		UntilField *string       `json:"until_field"`
		Offset     *string       `json:"offset"`
		Recheck    *query.Filter `json:"recheck"`
		Next       *string       `json:"next"`
	}
	err := payload.Convert(body, &read)
	s.Duration, s.UntilField, s.Offset, s.Recheck, s.Next = read.Duration, read.UntilField, read.Offset, read.Recheck, read.Next
	return err
}

func (s *Step) waitUntil(body payload.Rest) error {
	var read struct {
		Filter      query.Filter `json:"filter"`
		Timeout     string       `json:"timeout"`
		Next        *string      `json:"next"`
		TimeoutNext *string      `json:"timeout_next"`
	}
	err := payload.Convert(body, &read)
	s.Filter, s.Timeout, s.Next, s.TimeoutNext = &read.Filter, read.Timeout, read.Next, read.TimeoutNext
	return err
}

func (s Step) MarshalJSON() ([]byte, error) {
	shown := map[string]any{"id": s.ID, "type": s.Kind}
	for name, value := range map[string]*string{
		"label": s.Label, "next": s.Next, "default": s.Default, "duration": s.Duration,
		"until_field": s.UntilField, "offset": s.Offset, "timeout_next": s.TimeoutNext,
	} {
		if value != nil {
			shown[name] = *value
		}
	}
	if s.Filter != nil {
		shown["filter"] = s.Filter
	}
	if s.Recheck != nil {
		shown["recheck"] = s.Recheck
	}
	switch s.Kind {
	case Branch:
		shown["cases"] = append([]Case{}, s.Cases...)
	case Action:
		shown["action"], shown["config"] = s.Action, s.Config
	case WaitUntil:
		shown["timeout"] = s.Timeout
	}
	return json.Marshal(shown)
}

func (s *Step) Settings() map[string]any {
	settings, _ := s.Config.(map[string]any)
	return settings
}

func (s *Step) Successors() []string {
	candidates := []*string{s.Next, s.TimeoutNext}
	if s.Kind == Branch {
		candidates = nil
		for index := range s.Cases {
			candidates = append(candidates, s.Cases[index].Next)
		}
		candidates = append(candidates, s.Default)
	}
	var following []string
	for _, next := range candidates {
		if next != nil {
			following = append(following, *next)
		}
	}
	return following
}

func (d *Definition) Step(id string) *Step {
	for index := range d.Steps {
		if d.Steps[index].ID == id {
			return &d.Steps[index]
		}
	}
	return nil
}

func (d *Definition) Behaviour() Options {
	if d.Options == nil {
		return Options{OnPause: true}
	}
	return *d.Options
}

func (d *Definition) Acts() bool {
	for index := range d.Steps {
		if d.Steps[index].Kind == Action {
			return true
		}
	}
	return false
}
