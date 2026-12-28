package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
)

const (
	serviceVariable    = "service"
	serviceKeyVariable = "service_key"
	vectorSize         = 8
)

type Answer struct {
	Status int             `json:"status"`
	Text   string          `json:"text"`
	Object json.RawMessage `json:"object"`
	Tools  []ToolAnswer    `json:"tools"`
	Stop   string          `json:"stop"`
	Body   json.RawMessage `json:"body"`
	Kind   string          `json:"kind"`
	Usage  *[2]int         `json:"usage"`
}

type ToolAnswer struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type exchange struct{ route, body string }

type Service struct {
	listener net.Listener
	mu       sync.Mutex
	sides    map[string]int
	queued   [2][]Answer
	received [2][]exchange
}

func newService(sides [2]*Side) (*Service, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	service := &Service{listener: listener, sides: map[string]int{}}
	for index, side := range sides {
		key := fmt.Sprintf("service-key-of-side-%d", index)
		service.sides[key] = index
		side.variables[serviceVariable] = "http://" + listener.Addr().String()
		side.variables[serviceKeyVariable] = key
	}
	go func() { _ = http.Serve(listener, service) }()
	return service, nil
}

func (s *Service) queue(side int, written string) error {
	var answers []Answer
	if err := json.Unmarshal([]byte(written), &answers); err != nil {
		return fmt.Errorf("answers: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queued[side] = answers
	return nil
}

func (s *Service) take() (received [2][]exchange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	received, s.received = s.received, [2][]exchange{}
	return received
}

func (s *Service) sideOf(r *http.Request, body string) (int, bool) {
	written := []string{r.URL.RawQuery, body}
	for _, values := range r.Header {
		written = append(written, values...)
	}
	for key, side := range s.sides {
		if slices.ContainsFunc(written, func(text string) bool { return strings.Contains(text, key) }) {
			return side, true
		}
	}
	return 0, false
}

func readForm(kind string, body []byte) (string, bool) {
	media, parameters, err := mime.ParseMediaType(kind)
	if err != nil || !strings.HasPrefix(media, "multipart/") {
		return "", false
	}
	reader := multipart.NewReader(strings.NewReader(string(body)), parameters["boundary"])
	parts := map[string]any{}
	for {
		part, err := reader.NextPart()
		if err != nil {
			break
		}
		content, _ := io.ReadAll(part)
		parts[part.FormName()] = []string{part.FileName(), part.Header.Get("Content-Type"), string(content)}
	}
	written, err := json.Marshal(parts)
	return string(written), err == nil
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	side, known := s.sideOf(r, string(body))
	if !known {
		http.Error(w, `{"error":{"message":"unknown key"}}`, http.StatusUnauthorized)
		return
	}
	shown := string(body)
	if form, sent := readForm(r.Header.Get("Content-Type"), body); sent {
		shown = form
	}
	for key := range s.sides {
		shown = strings.ReplaceAll(shown, key, "service-key")
	}
	s.mu.Lock()
	s.received[side] = append(s.received[side], exchange{r.Method + " " + r.URL.Path, shown})
	answer := Answer{Text: "echo " + r.URL.Path}
	embedding := strings.HasSuffix(r.URL.Path, "/embeddings")
	if len(s.queued[side]) > 0 && !embedding {
		answer, s.queued[side] = s.queued[side][0], s.queued[side][1:]
	}
	s.mu.Unlock()
	content := answer.content(r.URL.Path)
	if embedding {
		content = embeddings(body)
	}
	w.Header().Set("Content-Type", cmp.Or(answer.Kind, "application/json"))
	w.WriteHeader(cmp.Or(answer.Status, http.StatusOK))
	_, _ = w.Write(content)
}

func (a *Answer) content(path string) []byte {
	if a.Body != nil {
		var text string
		if a.Kind != "" && json.Unmarshal(a.Body, &text) == nil {
			return []byte(text)
		}
		return a.Body
	}
	usage := [2]int{100, 20}
	if a.Usage != nil {
		usage = *a.Usage
	}
	text := cmp.Or(string(a.Object), a.Text)
	var answered map[string]any
	switch {
	case strings.HasSuffix(path, "/messages"):
		blocks := []any{map[string]any{"type": "text", "text": text}}
		for index, tool := range a.Tools {
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": fmt.Sprintf("call-%d", index), "name": tool.Name, "input": tool.Input})
		}
		if a.Object != nil {
			blocks = []any{map[string]any{"type": "tool_use", "id": "answer", "name": "respond", "input": a.Object}}
		}
		answered = map[string]any{"content": blocks, "stop_reason": cmp.Or(a.Stop, "end_turn"), "usage": map[string]int{"input_tokens": usage[0], "output_tokens": usage[1]}}
	case strings.HasSuffix(path, "/chat/completions"):
		var calls []any
		for index, tool := range a.Tools {
			calls = append(calls, map[string]any{"id": fmt.Sprintf("call-%d", index), "type": "function", "function": map[string]any{"name": tool.Name, "arguments": string(tool.Input)}})
		}
		reason := "stop"
		if calls != nil {
			reason = "tool_calls"
		}
		message := map[string]any{"role": "assistant", "content": text, "tool_calls": calls}
		answered = map[string]any{"choices": []any{map[string]any{"message": message, "finish_reason": cmp.Or(a.Stop, reason)}}, "usage": map[string]int{"prompt_tokens": usage[0], "completion_tokens": usage[1]}}
	default:
		answered = map[string]any{"text": text, "duration": 61.5}
	}
	written, _ := json.Marshal(answered)
	return written
}

func embeddings(body []byte) []byte {
	var asked struct{ Input []string }
	_ = json.Unmarshal(body, &asked)
	rows := make([]any, len(asked.Input))
	for index, text := range asked.Input {
		vector := make([]float64, vectorSize)
		for word := range strings.FieldsSeq(strings.ToLower(text)) {
			sum := sha256.Sum256([]byte(word))
			vector[int(sum[0])%vectorSize]++
		}
		rows[index] = map[string]any{"index": index, "embedding": vector}
	}
	written, _ := json.Marshal(map[string]any{"data": rows, "usage": map[string]int{"prompt_tokens": len(asked.Input)}})
	return written
}

func (c *Comparison) exchanged() (differences []Difference) {
	received := c.service.take()
	if len(received[0]) != len(received[1]) {
		return []Difference{{"pedidos ao serviço externo", fmt.Sprint(received[0]), fmt.Sprint(received[1])}}
	}
	for index, left := range received[0] {
		right := received[1][index]
		if left.route != right.route {
			differences = append(differences, Difference{"serviço externo", left.route, right.route})
			continue
		}
		for _, difference := range compareBodies(c.matcher, []byte(left.body), []byte(right.body)) {
			difference.Path = "serviço externo " + left.route + " " + difference.Path
			differences = append(differences, difference)
		}
	}
	return differences
}

func (c *Comparison) prepareAnswers(step Step) error {
	for index, side := range c.sides {
		written, err := expand(string(step.Answers), side.variables)
		if err != nil {
			return err
		}
		if err := c.service.queue(index, written); err != nil {
			return err
		}
	}
	return nil
}
