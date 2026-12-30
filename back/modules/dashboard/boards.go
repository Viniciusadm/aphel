package dashboard

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/tenant"
)

const (
	manageBoards = access.Permission("dashboard.manage_boards")
	boardType    = "dashboard.board"
	boardEvent   = "dashboard_board."
	invalidBoard = "invalid dashboard board"

	longestName     = 120
	longestTitle    = 80
	longestPageID   = 64
	mostPages       = 10
	mostPageWidgets = 12
	mostDevices     = 50
	leastRotation   = 5
	leastRefresh    = 10
	longestInterval = 3600
)

type Page struct {
	ID      string   `json:"id"`
	Title   string   `json:"title,default"`
	Widgets []Widget `json:"widgets,default"`
}

type Board struct {
	ID        string       `db:"id,key" json:"id"`
	Name      string       `db:"name" json:"name"`
	TeamID    *string      `db:"team_id" json:"team_id"`
	Period    Period       `db:"period" json:"period"`
	Pages     []Page       `db:"pages" json:"pages"`
	Rotation  uint16       `db:"rotation_seconds" json:"rotation_seconds"`
	Refresh   uint16       `db:"refresh_seconds" json:"refresh_seconds"`
	Devices   []string     `db:"devices,sparse" read:"(SELECT JSON_ARRAYAGG(d.device_id) FROM dashboard_board_devices d WHERE d.board_id = dashboard_boards.id)" json:"devices"`
	CreatedBy *string      `db:"created_by,fixed" json:"-"`
	CreatedAt clock.Moment `db:"created_at" json:"-"`
	UpdatedAt clock.Moment `db:"updated_at" json:"updated_at"`
}

type boardRequest struct {
	_        payload.Strict
	Name     string   `json:"name"`
	TeamID   *string  `json:"team_id"`
	Period   Period   `json:"period"`
	Pages    []Page   `json:"pages"`
	Rotation uint16   `json:"rotation_seconds"`
	Refresh  uint16   `json:"refresh_seconds"`
	Devices  []string `json:"devices,default"`
}

func (b *Board) snapshot() map[string]any {
	placed := 0
	for _, page := range b.Pages {
		placed += len(page.Widgets)
	}
	return map[string]any{
		"name": b.Name, "team_id": b.TeamID, "pages": len(b.Pages), "widgets": placed,
		"rotation_seconds": b.Rotation, "refresh_seconds": b.Refresh, "devices": b.Devices,
	}
}

func (b *Board) shownTo(scope *access.Scope, seen catalog) *Board {
	shown := *b
	shown.Pages = make([]Page, len(b.Pages))
	for index, page := range b.Pages {
		kept := []Widget{}
		for _, placed := range page.Widgets {
			if widget := seen.find(placed.Key); widget != nil && (scope.Token == nil || widget.DisplaySafe) {
				kept = append(kept, placed)
			}
		}
		page.Widgets = kept
		shown.Pages[index] = page
	}
	if scope.Token != nil {
		shown.Devices = []string{}
	}
	return &shown
}

func listBoards(ctx context.Context) ([]*Board, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	find := everyBoard
	if scope.Token != nil {
		find = func(ctx context.Context) ([]Board, error) { return boardsOfDevice(ctx, scope.Token.ID) }
	}
	found, err := find(ctx)
	if err != nil {
		return nil, err
	}
	seen, err := seenWidgets(ctx)
	shown := make([]*Board, len(found))
	for index := range found {
		shown[index] = found[index].shownTo(scope, seen)
	}
	return shown, err
}

func loadBoard(ctx context.Context, scope *access.Scope, written string) (*Board, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missingBoard()
	}
	board, err := findBoard(ctx, id)
	if err != nil {
		return nil, err
	}
	if board == nil || scope.Token != nil && !slices.Contains(board.Devices, scope.Token.ID) {
		return nil, missingBoard()
	}
	return board, nil
}

func getBoard(ctx context.Context, id string) (*Board, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	board, err := loadBoard(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	seen, err := seenWidgets(ctx)
	if err != nil {
		return nil, err
	}
	return board.shownTo(scope, seen), nil
}

func within(value uint16, field string, least int, problems *fault.Problems) {
	if int(value) < least || value > longestInterval {
		problems.Check(field, fmt.Sprintf("use de %d a %d segundos", least, longestInterval))
	}
}

func (r *boardRequest) team(arranging *arranger, problems *fault.Problems) (*string, error) {
	id := httpapi.Trimmed(r.TeamID)
	if id == "" {
		return nil, nil
	}
	found, err := arranging.resolve(&dashboard.SubjectRef{Kind: dashboard.TeamSubject, ID: id})
	if err != nil {
		return nil, err
	}
	if found == nil {
		problems.Check("team_id", "equipe inexistente ou sem acesso")
		return nil, nil
	}
	return &found.ID, nil
}

func (r *boardRequest) pages(arranging *arranger, problems *fault.Problems) ([]Page, Period) {
	if len(r.Pages) == 0 || len(r.Pages) > mostPages {
		problems.Check("pages", fmt.Sprintf("use de 1 a %d páginas", mostPages))
	}
	chosen, checked := r.Period, make([]Page, len(r.Pages))
	pages, widgets := map[string]bool{}, map[string]bool{}
	for index, page := range r.Pages {
		path := "pages." + strconv.Itoa(index)
		if strings.TrimSpace(page.ID) == "" || len(page.ID) > longestPageID || pages[page.ID] {
			problems.Check(path+".id", "cada página precisa de um id único")
		}
		pages[page.ID] = true
		if utf8.RuneCountInString(page.Title) > longestTitle {
			problems.Check(path+".title", fmt.Sprintf("use até %d caracteres", longestTitle))
		}
		if len(page.Widgets) > mostPageWidgets {
			problems.Check(path+".widgets", fmt.Sprintf("use até %d widgets por página", mostPageWidgets))
		}
		for _, widget := range page.Widgets {
			if widgets[widget.ID] {
				problems.Check(path+".widgets", "o id de cada widget precisa ser único no painel")
			}
			widgets[widget.ID] = true
		}
		var refused fault.Problems
		page.Title, page.Widgets = strings.TrimSpace(page.Title), arranging.checkWidgets(page.Widgets, &refused)
		chosen = r.Period.check(&refused)
		for _, problem := range refused {
			problems.Check(path+"."+problem.Field, problem.Message)
		}
		checked[index] = page
	}
	return checked, chosen
}

func (r *boardRequest) devices(problems *fault.Problems) []string {
	devices := []string{}
	for index, written := range r.Devices {
		id, valid := clock.ParseID(strings.TrimSpace(written))
		if !valid {
			problems.Check("devices."+strconv.Itoa(index), "dispositivo inválido")
		} else if !slices.Contains(devices, id) {
			devices = append(devices, id)
		}
	}
	if len(devices) > mostDevices {
		problems.Check("devices", fmt.Sprintf("use até %d dispositivos", mostDevices))
	}
	return devices
}

func (r *boardRequest) board(ctx context.Context) (*Board, error) {
	arranging, err := newArranger(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	board := &Board{Name: strings.TrimSpace(r.Name), Rotation: r.Rotation, Refresh: r.Refresh}
	if length := utf8.RuneCountInString(board.Name); length == 0 || length > longestName {
		problems.Check("name", fmt.Sprintf("use de 1 a %d caracteres", longestName))
	}
	if board.TeamID, err = r.team(arranging, &problems); err != nil {
		return nil, err
	}
	within(r.Rotation, "rotation_seconds", leastRotation, &problems)
	within(r.Refresh, "refresh_seconds", leastRefresh, &problems)
	board.Pages, board.Period = r.pages(arranging, &problems)
	board.Devices = r.devices(&problems)
	return board, problems.Failure(invalidBoard)
}

func (r refusal) failure() error {
	switch r {
	case nameTaken:
		taken := fault.Field("board name taken", "name", "já existe um painel com este nome")
		taken.Code = "dashboard_board_name_taken"
		return taken
	case missingReference:
		return fault.Field(invalidBoard, "devices", "algum dispositivo ou equipe não existe mais")
	}
	return nil
}

func replaceBoard(ctx context.Context, written string, request boardRequest) (*Board, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missingBoard()
	}
	return saveBoard(ctx, id, request)
}

func saveBoard(ctx context.Context, id string, request boardRequest) (*Board, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(manageBoards); err != nil {
		return nil, err
	}
	board, err := request.board(ctx)
	if err != nil {
		return nil, err
	}
	event, old := boardEvent+"created", any(nil)
	if id != "" {
		previous, err := loadBoard(ctx, scope, id)
		if err != nil {
			return nil, err
		}
		event, old = boardEvent+"updated", previous.snapshot()
	}
	board.ID, board.CreatedBy = id, &scope.UserID
	if id == "" {
		board.ID = clock.NewID()
	}
	boards.Touch(board, clock.Now(), id == "")
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return board, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		refused, err := writeBoard(ctx, tx, board, id == "")
		if err != nil || refused != "" {
			return cmp.Or(err, refused.failure())
		}
		return board.announce(ctx, tx, event, old, board.snapshot(), board.snapshot())
	})
}

func (b *Board) announce(ctx context.Context, tx *database.Tx, event string, old, updated, shown any) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: boardType, ID: b.ID}, Type: event, Payload: map[string]any{"board": shown},
		Changes: []change.Field{{Field: "board", Old: old, New: updated}},
	})
}

func removeBoard(ctx context.Context, written string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return missingBoard()
	}
	if err := scope.Require(manageBoards); err != nil {
		return err
	}
	board, err := loadBoard(ctx, scope, id)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deleteBoard(ctx, tx, id); err != nil {
			return err
		}
		return board.announce(ctx, tx, boardEvent+"deleted", board.snapshot(), nil, board.snapshot())
	})
}

func boardData(ctx context.Context, id, widget string) (*widgetData, error) {
	board, err := getBoard(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, page := range board.Pages {
		for _, placed := range page.Widgets {
			if placed.ID == widget {
				return dataOf(ctx, placed.Key, &dataRequest{Period: board.Period.query(), Settings: placed.Settings.value, Team: board.TeamID})
			}
		}
	}
	return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "this widget is not shown on the board")
}
