package dashboard

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/period"
	"aphel/portable"
)

const (
	boardsKey  = "dashboard_boards"
	teamKind   = "teams.team"
	mostBoards = 50
)

type packagePage struct {
	_       payload.Strict
	Title   string          `json:"title,default"`
	Widgets []packageWidget `json:"widgets,default"`
}

type packageBoard struct {
	_        payload.Strict
	Key      string        `json:"key"`
	Name     string        `json:"name"`
	Team     *string       `json:"team,omitempty"`
	Period   string        `json:"period,default"`
	Rotation uint16        `json:"rotation_seconds,default"`
	Refresh  uint16        `json:"refresh_seconds,default"`
	Pages    []packagePage `json:"pages"`
}

func (b *packageBoard) Defaults() { b.Period, b.Rotation, b.Refresh = string(period.Today), 30, 60 }

func (b *packageBoard) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: b.Name}, {Name: "team", Value: b.Team}, {Name: "period", Value: b.Period},
		{Name: "rotation_seconds", Value: b.Rotation}, {Name: "refresh_seconds", Value: b.Refresh}, {Name: "pages", Value: b.Pages},
	}
}

var boardsSection = &portable.Section[[]packageBoard]{Name: boardsKey, Place: 131, Read: exportBoards, Check: checkBoards, Steps: boardSteps}

type keyedBoards struct {
	*references
	boards []Board
	keys   []configuration.Keyed
	teams  map[string]string
}

func loadKeyedBoards(ctx context.Context) (*keyedBoards, error) {
	found, err := everyBoard(ctx)
	if err != nil {
		return nil, err
	}
	keyed := &keyedBoards{boards: found}
	if keyed.keys, err = portable.Keyed(ctx, boardType, found, func(board *Board) configuration.Named {
		return configuration.Named{ID: board.ID, Name: board.Name}
	}); err != nil {
		return nil, err
	}
	if keyed.teams, err = configuration.ReferenceKeys(ctx, teamKind); err != nil {
		return nil, err
	}
	keyed.references, err = newReferences(ctx)
	return keyed, err
}

func (k *keyedBoards) entry(ctx context.Context, index int) (*packageBoard, error) {
	board := &k.boards[index]
	entry := &packageBoard{
		Key: k.keys[index].Key, Name: board.Name, Period: string(board.Period.Preset), Rotation: board.Rotation, Refresh: board.Refresh, Pages: make([]packagePage, len(board.Pages)),
	}
	if board.Period.Preset == period.Custom {
		entry.Period = string(period.Today)
	}
	if board.TeamID != nil {
		if key, known := k.teams[*board.TeamID]; known {
			entry.Team = &key
		}
	}
	for place, page := range board.Pages {
		widgets, err := k.exported(ctx, page.Widgets)
		if err != nil {
			return nil, err
		}
		entry.Pages[place] = packagePage{Title: page.Title, Widgets: widgets}
	}
	return entry, nil
}

func exportBoards(ctx context.Context) (any, error) {
	known, err := loadKeyedBoards(ctx)
	if err != nil || len(known.boards) == 0 {
		return nil, err
	}
	entries := make([]*packageBoard, len(known.boards))
	for index := range known.boards {
		if entries[index], err = known.entry(ctx, index); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func checkBoards(ctx context.Context, whole *configuration.Package, content []packageBoard, issues *portable.Issues) error {
	if len(content) > mostBoards {
		issues.Add("", "too_many_boards", fmt.Sprintf("at most %d boards", mostBoards))
	}
	known, err := newReferences(ctx)
	if err != nil {
		return err
	}
	teams, err := configuration.PackageReferenceKeys(ctx, whole, teamKind)
	if err != nil {
		return err
	}
	stored, err := configuration.ReferenceKeys(ctx, teamKind)
	if err != nil {
		return err
	}
	for _, key := range stored {
		teams[key] = true
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for index := range content {
		board, path := &content[index], strconv.Itoa(index)+"."
		issues.Key(board.Key, path+"key", keys)
		name := strings.ToLower(strings.TrimSpace(board.Name))
		if length := utf8.RuneCountInString(name); length == 0 || length > longestName {
			issues.Add(path+"name", "invalid_name", fmt.Sprintf("must have 1 to %d characters", longestName))
		} else if names[name] {
			issues.Add(path+"name", "duplicate_name", "is repeated")
		}
		names[name] = true
		if board.Team != nil && !teams[*board.Team] {
			issues.Add(path+"team", "unknown_reference", "must be a team key of the package or installation")
		}
		if !namedPeriod(board.Period) {
			issues.Add(path+"period", "invalid_period", "must be a period preset other than custom")
		}
		checkInterval(board.Rotation, path+"rotation_seconds", leastRotation, issues)
		checkInterval(board.Refresh, path+"refresh_seconds", leastRefresh, issues)
		known.checkPages(board.Pages, path+"pages", issues)
	}
	return nil
}

func checkInterval(value uint16, path string, least int, issues *portable.Issues) {
	if int(value) < least || value > longestInterval {
		issues.Add(path, "out_of_range", fmt.Sprintf("must be %d to %d", least, longestInterval))
	}
}

func (r *references) checkPages(pages []packagePage, path string, issues *portable.Issues) {
	if len(pages) == 0 || len(pages) > mostPages {
		issues.Add(path, "invalid_pages", fmt.Sprintf("must have 1 to %d pages", mostPages))
	}
	for index := range pages {
		page, place := &pages[index], path+"."+strconv.Itoa(index)
		if utf8.RuneCountInString(page.Title) > longestTitle {
			issues.Add(place+".title", "too_long", fmt.Sprintf("must have at most %d characters", longestTitle))
		}
		if len(page.Widgets) > mostPageWidgets {
			issues.Add(place+".widgets", "too_many_widgets", fmt.Sprintf("at most %d widgets per page", mostPageWidgets))
		}
		for position := range page.Widgets {
			r.checkWidget(&page.Widgets[position], place+".widgets."+strconv.Itoa(position), issues)
		}
	}
}

func boardSteps(ctx context.Context, _ *configuration.Package, content []packageBoard, _ time.Time) ([]portable.Step, error) {
	known, err := loadKeyedBoards(ctx)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		item := configuration.NewItem(boardsKey, "board", entry.Key, entry.Name)
		place := slices.IndexFunc(known.keys, func(keyed configuration.Keyed) bool { return keyed.Key == entry.Key })
		board := &Board{ID: clock.NewID(), Devices: []string{}}
		if place < 0 {
			item = item.Created(entry.snapshot().New())
		} else {
			current, err := known.entry(ctx, place)
			if err != nil {
				return nil, err
			}
			board.ID, board.Devices = known.boards[place].ID, known.boards[place].Devices
			item = item.Compared(configuration.Diff(current.snapshot(), entry.snapshot()))
		}
		steps[index] = portable.Step{Item: item, Reference: boardType, ID: board.ID, Write: known.installing(entry, board, place < 0)}
	}
	return steps, nil
}

func (k *keyedBoards) installing(entry *packageBoard, board *Board, created bool) func(context.Context, *database.Tx, *configuration.Run) error {
	return func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		board.Name, board.Period = strings.TrimSpace(entry.Name), Period{Preset: period.Preset(entry.Period)}
		board.Rotation, board.Refresh, board.Pages = entry.Rotation, entry.Refresh, make([]Page, len(entry.Pages))
		for index, page := range entry.Pages {
			id := "p" + strconv.Itoa(index+1)
			widgets, err := k.installed(ctx, run, page.Widgets, func(position int, _ string) string { return id + "-w" + strconv.Itoa(position+1) })
			if err != nil {
				return err
			}
			board.Pages[index] = Page{id, strings.TrimSpace(page.Title), widgets}
		}
		if entry.Team != nil {
			team, err := k.find(ctx, run, teamKind, *entry.Team)
			if err != nil {
				return err
			}
			if team == "" {
				return fault.New(fault.Validation, "", fmt.Sprintf("the board %s references the team %s, which was not applied", entry.Key, *entry.Team))
			}
			board.TeamID = &team
		}
		boards.Touch(board, run.Applied.At, created)
		refused, err := writeBoard(ctx, tx, board, created)
		switch refused {
		case nameTaken:
			return fault.New(fault.Validation, "", "another board is already named "+entry.Name)
		case missingReference:
			return fault.New(fault.Validation, "", "the board references a missing team")
		}
		return err
	}
}
