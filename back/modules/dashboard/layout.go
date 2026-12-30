package dashboard

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/payload"
	"aphel/period"
)

const (
	layoutVersion   = 1
	mostWidgets     = 24
	largestSettings = 2048
)

var (
	widgetID    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	periodNames = dashboard.PeriodNames{Preset: "period.preset", From: "period.from", To: "period.to"}
	plainKey    = strings.NewReplacer("_", "-", ".", "-")
)

type document struct{ value any }

func (d *document) UnmarshalJSON(content []byte) error { return payload.Decode(content, &d.value) }

func (d document) MarshalJSON() ([]byte, error) { return payload.Encode(d.value) }

type Period struct {
	Preset period.Preset `json:"preset"`
	From   *string       `json:"from"`
	To     *string       `json:"to"`
}

var usualPeriod = Period{Preset: period.Month}

func (p *Period) query() dashboard.PeriodQuery {
	return dashboard.PeriodQuery{Preset: new(string(p.Preset)), From: p.From, To: p.To}
}

func periodOf(chosen period.Selection) Period {
	written := func(day *time.Time) *string {
		if day == nil {
			return nil
		}
		return new(day.Format(period.DayLayout))
	}
	return Period{chosen.Preset, written(chosen.From), written(chosen.To)}
}

type Widget struct {
	ID       string         `json:"id"`
	Key      string         `json:"key"`
	Size     dashboard.Size `json:"size"`
	Settings document       `json:"settings,default"`
}

type Layout struct {
	Widgets []Widget              `json:"widgets"`
	Period  Period                `json:"period"`
	Subject *dashboard.SubjectRef `json:"subject"`
	Compare bool                  `json:"compare_to_previous,default"`
}

type layoutRequest struct {
	_ payload.Strict
	Layout
}

type layoutView struct {
	Layout
	Default bool `json:"is_default"`
}

type storedLayout struct {
	Widgets []Widget              `json:"widgets"`
	Period  Period                `json:"period"`
	Subject *dashboard.SubjectRef `json:"subject,omitempty"`
	Compare bool                  `json:"compare_to_previous"`
	Version int                   `json:"version"`
}

func (l *Layout) stored() *storedLayout {
	return &storedLayout{l.Widgets, l.Period, l.Subject, l.Compare, layoutVersion}
}

func readLayout(content []byte) *Layout {
	layout := &Layout{}
	if len(content) == 0 || payload.Decode(content, layout) != nil {
		return nil
	}
	return layout
}

type arranger struct {
	scope    *access.Scope
	widgets  catalog
	subjects func() (*dashboard.Options, error)
}

func newArranger(ctx context.Context) (*arranger, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	seen, err := seenWidgets(ctx)
	return &arranger{scope, seen, sync.OnceValues(func() (*dashboard.Options, error) { return loadSubjects(ctx) })}, err
}

func (a *arranger) resolve(wanted *dashboard.SubjectRef) (*dashboard.SubjectRef, error) {
	if wanted == nil {
		return nil, nil
	}
	options, err := a.subjects()
	if err != nil {
		return nil, err
	}
	if found := options.Resolve(*wanted); found != nil {
		return &found.SubjectRef, nil
	}
	return nil, nil
}

func (a *arranger) usual() *Layout {
	ordered := slices.DeleteFunc(slices.Clone(a.widgets), func(widget *dashboard.Widget) bool { return widget.Order == nil })
	slices.SortFunc(ordered, func(left, right *dashboard.Widget) int {
		return cmp.Or(cmp.Compare(*left.Order, *right.Order), strings.Compare(left.Key, right.Key))
	})
	layout := &Layout{Widgets: []Widget{}, Period: usualPeriod}
	for _, widget := range ordered[:min(len(ordered), mostWidgets)] {
		layout.Widgets = append(layout.Widgets, Widget{"default-" + plainKey.Replace(widget.Key), widget.Key, sizeOf(widget), document{defaults(widget)}})
	}
	return layout
}

func (a *arranger) visible(layout *Layout) (*Layout, error) {
	seen := &Layout{Widgets: []Widget{}, Period: usualPeriod, Compare: layout.Compare}
	for _, placed := range layout.Widgets {
		widget := a.widgets.find(placed.Key)
		if widget == nil {
			continue
		}
		if settings, problems := normalized(widget, placed.Settings.value); len(problems) == 0 {
			placed.Settings.value = settings
		} else {
			placed.Settings.value = defaults(widget)
		}
		seen.Widgets = append(seen.Widgets, placed)
	}
	written := layout.Period.query()
	if chosen, problems := written.Selection(periodNames); len(problems) == 0 {
		seen.Period = periodOf(chosen)
	}
	var err error
	seen.Subject, err = a.resolve(layout.Subject)
	return seen, err
}

func checkSettings(written document, path string, problems *fault.Problems) bool {
	content, err := payload.Encode(written.value)
	if err == nil && len(content) <= largestSettings {
		return true
	}
	problems.Check(path+".settings", fmt.Sprintf("must have at most %d bytes", largestSettings))
	return false
}

func (a *arranger) checkWidgets(placed []Widget, problems *fault.Problems) []Widget {
	if len(placed) > mostWidgets {
		problems.Check("widgets", fmt.Sprintf("must have at most %d widgets", mostWidgets))
	}
	ids, kept := map[string]bool{}, []Widget{}
	for index, written := range placed {
		path := "widgets." + strconv.Itoa(index)
		if !widgetID.MatchString(written.ID) {
			problems.Check(path+".id", "must have 1 to 64 letters, digits, hyphens or underscores")
		} else if ids[written.ID] {
			problems.Check(path+".id", "is repeated")
		}
		ids[written.ID] = true
		widget := a.widgets.find(written.Key)
		if widget == nil {
			problems.Check(path+".key", "is not an available widget")
			continue
		}
		if !checkSettings(written.Settings, path, problems) {
			continue
		}
		settings, refused := normalized(widget, written.Settings.value)
		for _, problem := range refused {
			problems.Check(path+"."+problem.Field, problem.Message)
		}
		written.Settings.value = settings
		kept = append(kept, written)
	}
	return kept
}

func (p *Period) check(problems *fault.Problems) Period {
	written := p.query()
	if _, err := written.Resolve(periodNames, clock.Now(), time.UTC); err != nil {
		*problems = append(*problems, fault.From(err).Fields...)
	}
	chosen, _ := written.Selection(periodNames)
	return periodOf(chosen)
}

func (a *arranger) check(layout *Layout, problems *fault.Problems) (*Layout, error) {
	checked := &Layout{Widgets: a.checkWidgets(layout.Widgets, problems), Period: layout.Period.check(problems), Compare: layout.Compare}
	var err error
	if checked.Subject, err = a.resolve(layout.Subject); err == nil && layout.Subject != nil && checked.Subject == nil {
		problems.Check("subject.id", "is not a user or team visible to you")
	}
	return checked, err
}

func (a *arranger) fallback(ctx context.Context) (*layoutView, error) {
	written, err := storedDefault(ctx)
	if err != nil {
		return nil, err
	}
	if general := readLayout(written); general != nil {
		seen, err := a.visible(general)
		if err != nil {
			return nil, err
		}
		return &layoutView{*seen, true}, nil
	}
	return &layoutView{*a.usual(), true}, nil
}

func currentLayout(ctx context.Context) (*layoutView, error) {
	arranging, err := newArranger(ctx)
	if err != nil {
		return nil, err
	}
	written, err := layoutOf(ctx, arranging.scope.UserID)
	if err != nil {
		return nil, err
	}
	own := readLayout(written)
	if own == nil {
		return arranging.fallback(ctx)
	}
	seen, err := arranging.visible(own)
	if err != nil {
		return nil, err
	}
	return &layoutView{*seen, false}, nil
}

func saveLayout(ctx context.Context, request layoutRequest) (*layoutView, error) {
	arranging, err := newArranger(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	checked, err := arranging.check(&request.Layout, &problems)
	if err != nil {
		return nil, err
	}
	if err := problems.Failure("invalid dashboard layout"); err != nil {
		return nil, err
	}
	return &layoutView{*checked, false}, storeLayout(ctx, arranging.scope.UserID, checked.stored())
}

func resetLayout(ctx context.Context) (*layoutView, error) {
	arranging, err := newArranger(ctx)
	if err != nil {
		return nil, err
	}
	if err := forgetLayout(ctx, arranging.scope.UserID); err != nil {
		return nil, err
	}
	return arranging.fallback(ctx)
}
