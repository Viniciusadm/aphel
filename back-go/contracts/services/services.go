package services

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"aphel/text"
)

const (
	Key     = "service_catalog"
	Type    = "service_catalog.service"
	Read    = "service_catalog.read"
	Manage  = "service_catalog.manage"
	longest = 365

	ForCustomers = "customer"
	ForStaff     = "internal"
	ForBoth      = "both"

	Manual     = "manual"
	Assisted   = "assisted"
	Autonomous = "autonomous"
)

type Service struct {
	ID           string
	Name         string
	Description  *string
	TeamID       *string
	Priority     string
	Execution    string
	Required     []string
	Instructions *string
	Requestable  bool
	Audience     string
	Tasks        []string
	Archived     bool
}

type Task struct {
	Key       string
	Title     string
	DueInDays *int
	ForAI     bool
}

type Catalog interface {
	Find(ctx context.Context, id string) (*Service, error)
	Active(ctx context.Context) ([]Service, error)
}

func (s *Service) Serves(internal bool) bool {
	return s.Audience == ForBoth || (s.Audience == ForStaff) == internal
}

func (s *Service) Templates() []Task {
	var found []Task
	for _, line := range s.Tasks {
		task, valid := ParseTask(line)
		if valid && task.Key != "" && !slices.ContainsFunc(found, func(known Task) bool { return known.Key == task.Key }) {
			found = append(found, task)
		}
	}
	return found
}

var (
	marked = regexp.MustCompile(`(?i)^\[(ia|ai)\]\s*`)
	dated  = regexp.MustCompile(`(?i)\s*\(\s*(\d+)\s*(dias|dia|days|day|d)\s*\)$`)
)

func ParseTask(line string) (Task, bool) {
	title := strings.TrimSpace(line)
	task := Task{ForAI: marked.MatchString(title)}
	title = strings.TrimSpace(marked.ReplaceAllString(title, ""))
	if found := dated.FindStringSubmatchIndex(title); found != nil {
		if days, err := strconv.Atoi(title[found[2]:found[3]]); err == nil && days <= longest {
			task.DueInDays, title = &days, title[:found[0]]
		}
	}
	task.Title = strings.TrimSpace(title)
	task.Key = TaskKey(task.Title)
	return task, task.Title != ""
}

func TaskKey(title string) string {
	return strings.Join(strings.FieldsFunc(text.Fold(title), func(letter rune) bool {
		return !unicode.IsLetter(letter) && !unicode.IsNumber(letter)
	}), "_")
}
