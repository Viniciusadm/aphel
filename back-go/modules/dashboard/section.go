package dashboard

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/dashboard"
	"aphel/database"
	"aphel/payload"
	"aphel/period"
	"aphel/portable"
)

const (
	sectionKey  = "dashboard"
	sectionItem = "dashboard_layout"
)

type packageWidget struct {
	_        payload.Strict
	Key      string         `json:"key"`
	Size     string         `json:"size"`
	Settings map[string]any `json:"settings,default,omitempty"`
}

type packageLayout struct {
	_       payload.Strict
	Widgets []packageWidget `json:"widgets"`
	Period  *string         `json:"period,omitempty"`
}

var section = &portable.Section[packageLayout]{Name: sectionKey, Place: 130, Read: exportLayout, Check: checkLayout, Steps: layoutSteps}

type references struct {
	widgets catalog
	keys    map[string]map[string]string
}

func newReferences(ctx context.Context) (*references, error) {
	known, err := loadWidgets(ctx)
	return &references{known, map[string]map[string]string{}}, err
}

func (r *references) of(widget string) []dashboard.ReferenceSetting {
	if known := r.widgets.find(widget); known != nil {
		return known.References
	}
	return nil
}

func (r *references) stored(ctx context.Context, kind string) (map[string]string, error) {
	if known, loaded := r.keys[kind]; loaded {
		return known, nil
	}
	keys, err := configuration.ReferenceKeys(ctx, kind)
	r.keys[kind] = keys
	return keys, err
}

func (r *references) exported(ctx context.Context, placed []Widget) ([]packageWidget, error) {
	written := make([]packageWidget, len(placed))
	for index, widget := range placed {
		stored, _ := widget.Settings.value.(map[string]any)
		settings := make(map[string]any, len(stored))
		for key, value := range stored {
			settings[key] = value
		}
		for _, reference := range r.of(widget.Key) {
			value, given := settings[reference.Field]
			if !given {
				continue
			}
			if reference.PackageField == "" {
				settings[reference.Field] = nil
				continue
			}
			delete(settings, reference.Field)
			keys, err := r.stored(ctx, reference.Kind)
			if err != nil {
				return nil, err
			}
			id, _ := value.(string)
			settings[reference.PackageField] = nil
			if key, known := keys[id]; known {
				settings[reference.PackageField] = key
			}
		}
		written[index] = packageWidget{Key: widget.Key, Size: string(widget.Size), Settings: settings}
	}
	return written, nil
}

func (r *references) installed(ctx context.Context, run *configuration.Run, written []packageWidget, id func(index int, key string) string) ([]Widget, error) {
	placed := make([]Widget, len(written))
	for index, widget := range written {
		settings := make(map[string]any, len(widget.Settings))
		for key, value := range widget.Settings {
			settings[key] = value
		}
		for _, reference := range r.of(widget.Key) {
			value, given := settings[reference.PackageField]
			if reference.PackageField == "" || !given {
				continue
			}
			delete(settings, reference.PackageField)
			settings[reference.Field] = nil
			key, _ := value.(string)
			found, err := r.find(ctx, run, reference.Kind, key)
			if err != nil {
				return nil, err
			}
			if found != "" {
				settings[reference.Field] = found
			}
		}
		placed[index] = Widget{id(index, widget.Key), widget.Key, dashboard.Size(widget.Size), document{settings}}
	}
	return placed, nil
}

func (r *references) find(ctx context.Context, run *configuration.Run, kind, key string) (string, error) {
	if resolved := run.Applied.Resolved(kind, key); resolved != "" {
		return resolved, nil
	}
	keys, err := r.stored(ctx, kind)
	if err != nil {
		return "", err
	}
	for id, known := range keys {
		if known == key {
			return id, nil
		}
	}
	return "", nil
}

func (r *references) checkWidget(widget *packageWidget, path string, issues *portable.Issues) {
	if r.widgets.find(widget.Key) == nil {
		issues.Add(path+".key", "unknown_widget", "is not a widget known by this Aphel")
	}
	if !slices.Contains(dashboard.Small.Choices(), widget.Size) {
		issues.Add(path+".size", "invalid_size", "must be small, medium or large")
	}
	settings := widget.Settings
	if settings == nil {
		settings = map[string]any{}
	}
	if content, err := payload.Encode(settings); err != nil || len(content) > largestSettings {
		issues.Add(path+".settings", "settings_too_large", fmt.Sprintf("must have at most %d bytes", largestSettings))
	}
}

func (r *references) checkReferences(ctx context.Context, whole *configuration.Package, widget *packageWidget, path string, issues *portable.Issues) error {
	for _, reference := range r.of(widget.Key) {
		if widget.Settings[reference.Field] != nil {
			issues.Add(path+".settings."+reference.Field, "not_portable", "use the portable reference key or null in a package")
		}
		value := widget.Settings[reference.PackageField]
		if reference.PackageField == "" || value == nil {
			continue
		}
		declared, err := configuration.PackageReferenceKeys(ctx, whole, reference.Kind)
		if err != nil {
			return err
		}
		stored, err := r.stored(ctx, reference.Kind)
		if err != nil {
			return err
		}
		key, isText := value.(string)
		known := declared[key]
		for _, existing := range stored {
			known = known || existing == key
		}
		if !isText || !known {
			issues.Add(path+".settings."+reference.PackageField, "unknown_reference", "must be an available reference key of the package or installation")
		}
	}
	return nil
}

func namedPeriod(written string) bool {
	return period.Preset(written).Known() && period.Preset(written) != period.Custom
}

func checkLayout(ctx context.Context, whole *configuration.Package, content packageLayout, issues *portable.Issues) error {
	known, err := newReferences(ctx)
	if err != nil {
		return err
	}
	if len(content.Widgets) > mostWidgets {
		issues.Add("widgets", "too_many_widgets", fmt.Sprintf("at most %d widgets", mostWidgets))
	}
	if content.Period != nil && !namedPeriod(*content.Period) {
		issues.Add("period", "invalid_period", "must be today, last_7_days, month or quarter")
	}
	for index := range content.Widgets {
		path := "widgets." + strconv.Itoa(index)
		known.checkWidget(&content.Widgets[index], path, issues)
		if err := known.checkReferences(ctx, whole, &content.Widgets[index], path, issues); err != nil {
			return err
		}
	}
	return nil
}

func (r *references) installedLayout(ctx context.Context) (written *packageLayout, exists bool, err error) {
	content, err := storedDefault(ctx)
	if err != nil || content == nil {
		return nil, false, err
	}
	layout := readLayout(content)
	if layout == nil {
		return nil, true, nil
	}
	written = &packageLayout{}
	if layout.Period.Preset != period.Custom {
		written.Period = new(string(layout.Period.Preset))
	}
	written.Widgets, err = r.exported(ctx, layout.Widgets)
	return written, true, err
}

func exportLayout(ctx context.Context) (any, error) {
	known, err := newReferences(ctx)
	if err != nil {
		return nil, err
	}
	written, _, err := known.installedLayout(ctx)
	if err != nil || written == nil {
		return nil, err
	}
	return written, nil
}

func (l *packageLayout) keys() any {
	if l == nil {
		return nil
	}
	keys := make([]string, len(l.Widgets))
	for index, widget := range l.Widgets {
		keys[index] = widget.Key
	}
	return keys
}

func (l *packageLayout) period() string {
	if l.Period == nil {
		return string(period.Month)
	}
	return *l.Period
}

func same(left, right []packageWidget) (bool, error) {
	one, err := payload.Encode(left)
	if err != nil {
		return false, err
	}
	other, err := payload.Encode(right)
	return bytes.Equal(one, other), err
}

func compareLayouts(item configuration.Item, current, proposed *packageLayout) (configuration.Item, error) {
	if current != nil && current.period() == proposed.period() {
		if equal, err := same(current.Widgets, proposed.Widgets); err != nil || equal {
			return item.Compared(nil), err
		}
	}
	changes := []configuration.Change{{Property: "widgets", Current: current.keys(), Proposed: proposed.keys()}}
	var chosen any
	if current != nil {
		chosen = current.period()
	}
	if chosen != proposed.period() {
		changes = append(changes, configuration.Change{Property: "period", Current: chosen, Proposed: proposed.period()})
	}
	return item.Compared(changes), nil
}

func layoutSteps(ctx context.Context, _ *configuration.Package, content packageLayout, _ time.Time) ([]portable.Step, error) {
	known, err := newReferences(ctx)
	if err != nil {
		return nil, err
	}
	current, exists, err := known.installedLayout(ctx)
	if err != nil {
		return nil, err
	}
	item := configuration.NewItem(sectionKey, sectionItem, "default", "Dashboard")
	if !exists {
		item = item.Created([]configuration.Change{{Property: "widgets", Proposed: content.keys()}})
	} else if item, err = compareLayouts(item, current, &content); err != nil {
		return nil, err
	}
	return []portable.Step{{Item: item, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		placed, err := known.installed(ctx, run, content.Widgets, func(index int, key string) string {
			return fmt.Sprintf("widget-%d-%s", index+1, plainKey.Replace(key))
		})
		if err != nil {
			return err
		}
		layout := &Layout{Widgets: placed, Period: Period{Preset: period.Preset(content.period())}}
		return storeDefault(ctx, tx, layout.stored(), clock.Moment{Time: run.Applied.At})
	}}}, nil
}
