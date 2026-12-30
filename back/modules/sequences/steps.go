package sequences

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/mailtext"
	"aphel/payload"
)

type stepRequest struct {
	_          payload.Strict
	ID         *string  `json:"id"`
	Kind       stepKind `json:"kind"`
	WaitDays   *uint32  `json:"wait_days"`
	TemplateID *string  `json:"template_id"`
	Subject    *string  `json:"subject"`
	HTML       *string  `json:"body_html"`
	Title      *string  `json:"title"`
}

type stepCheck struct {
	current   []step
	templates map[string]string
	problems  *fault.Problems
	path      string
	threaded  bool
	used      map[string]bool
}

func (c *stepCheck) problem(field, message string) { report(c.problems, c.path+field, message) }

func singleLine(written *string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(httpapi.Trimmed(written)))
}

func (c *stepCheck) identity(written *string) string {
	if written != nil {
		id, valid := clock.ParseID(*written)
		if valid && !c.used[id] && slices.ContainsFunc(c.current, func(one step) bool { return one.ID == id }) {
			c.used[id] = true
			return id
		}
	}
	return clock.NewID()
}

func checkSteps(wanted []stepRequest, current []step, templates map[string]string, problems *fault.Problems) []step {
	if len(wanted) > mostSteps {
		report(problems, "steps", "must have at most 30 steps")
		wanted = wanted[:mostSteps]
	}
	check := &stepCheck{current: current, templates: templates, problems: problems, used: map[string]bool{}}
	steps := make([]step, 0, len(wanted))
	for index := range wanted {
		check.path = "steps." + strconv.Itoa(index) + "."
		request := &wanted[index]
		if !slices.Contains(stepKinds, string(request.Kind)) {
			check.problem("kind", "must be auto_email, manual_email, call, linkedin, task or wait")
			continue
		}
		made := step{ID: check.identity(request.ID), Position: uint32(index), Kind: request.Kind}
		if made.Kind == wait {
			made.WaitDays = check.waiting(request.WaitDays)
		}
		if made.Kind.email() {
			check.message(request, &made)
		}
		if made.Kind != wait && made.Kind != autoEmail {
			check.title(request.Title, &made)
		}
		steps = append(steps, made)
	}
	return steps
}

func (c *stepCheck) waiting(days *uint32) uint32 {
	if days == nil || *days < 1 || *days > longestWait {
		c.problem("wait_days", "must be between 1 and 365 business days")
		return 0
	}
	return *days
}

func (c *stepCheck) message(request *stepRequest, made *step) {
	if written := httpapi.Trimmed(request.TemplateID); written != "" {
		if id, valid := clock.ParseID(written); valid && c.holds(id) {
			made.TemplateID = &id
		} else {
			c.problem("template_id", "must be an e-mail template of the organization")
		}
	}
	made.Subject = singleLine(request.Subject)
	if utf8.RuneCountInString(made.Subject) > longestSubject {
		c.problem("subject", "must have at most 998 characters")
	}
	if written := httpapi.Trimmed(request.HTML); written != "" {
		if made.HTML = new(mailtext.Sanitize(written)); len(*made.HTML) > largestBody {
			c.problem("body_html", fmt.Sprintf("must have at most %d bytes", largestBody))
		}
	}
	if made.TemplateID == nil {
		if made.HTML == nil {
			c.problem("body_html", "requires template_id or body_html")
		}
		if made.Subject == "" && (made.Kind != autoEmail || !c.threaded) {
			c.problem("subject", "requires template_id or a subject (follow-up e-mails may reuse the conversation subject)")
		}
	}
	c.threaded = c.threaded || made.Kind == autoEmail
}

func (c *stepCheck) holds(template string) bool {
	_, known := c.templates[template]
	return known
}

func (c *stepCheck) title(written *string, made *step) {
	made.Title = singleLine(written)
	switch {
	case utf8.RuneCountInString(made.Title) > longestTitle:
		c.problem("title", "must have at most 200 characters")
	case made.Title == "" && made.Kind != manualEmail:
		c.problem("title", "must not be empty")
	}
}
