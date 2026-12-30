package preferences

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	mostItems   = 100
	longestHome = 200

	preferencesQuery = "SELECT u.locale, p.keyboard_shortcuts, p.keybindings, p.navigation, p.ui_plugin, JSON_EXTRACT(o.settings, '$.keybindings'), " +
		"NULLIF(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(o.settings, '$.ui_plugin')), 'null'), '') FROM users u " +
		"LEFT JOIN user_preferences p ON p.user_id = u.id LEFT JOIN organization_settings o ON o.id = 1 WHERE u.id = ?"
)

var (
	locales   = []string{"pt-BR", "en"}
	itemShape = regexp.MustCompile(`^[A-Za-z0-9_\-:./]{1,80}$`)
)

type Navigation struct {
	_ payload.Strict

	Order  []string `json:"order,default"`
	Hidden []string `json:"hidden,default"`
	Home   *string  `json:"home"`
}

type Preferences struct {
	Shortcuts          bool        `json:"keyboard_shortcuts"`
	Keybindings        Keybindings `json:"keybindings"`
	KeybindingsDefault Keybindings `json:"keybindings_default"`
	Locale             *string     `json:"locale"`
	Navigation         savedMenu   `json:"navigation"`
	Interface          *string     `json:"ui_plugin"`
	InterfaceDefault   *string     `json:"ui_plugin_default"`
	InterfaceEffective *string     `json:"effective_ui_plugin"`
}

type savedMenu struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
	Home   *string  `json:"home"`
}

type update struct {
	_ payload.Strict

	Shortcuts   *bool                    `json:"keyboard_shortcuts"`
	Keybindings *Keybindings             `json:"keybindings"`
	Locale      payload.Optional[string] `json:"locale"`
	Navigation  *Navigation              `json:"navigation"`
	Interface   payload.Optional[string] `json:"ui_plugin"`
}

func initial() *Preferences {
	return &Preferences{
		Shortcuts:          true,
		Keybindings:        Keybindings{},
		KeybindingsDefault: Keybindings{},
		Navigation:         savedMenu{Order: []string{}, Hidden: []string{}},
	}
}

func scan(row database.Row) (Preferences, error) {
	found := initial()
	var shortcuts *bool
	var own, shared, menu database.Stored[any]
	err := row.Scan(&found.Locale, &shortcuts, &own, &menu, &found.Interface, &shared, &found.InterfaceDefault)
	found.Shortcuts = shortcuts == nil || *shortcuts
	found.Keybindings, found.KeybindingsDefault = keybindingsIn(own.Value), keybindingsIn(shared.Value)
	if written, ok := menu.Value.(map[string]any); ok {
		found.Navigation.Order, found.Navigation.Hidden = texts(written["order"]), texts(written["hidden"])
		if home, ok := written["home"].(string); ok {
			found.Navigation.Home = &home
		}
	}
	return *found, err
}

func texts(value any) []string {
	items, _ := value.([]any)
	found := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			found = append(found, text)
		}
	}
	return found
}

func keybindingsIn(value any) Keybindings {
	entries, _ := value.(map[string]any)
	found := make(Keybindings, len(entries))
	for action, chords := range entries {
		if _, listed := chords.([]any); listed {
			found[action] = texts(chords)
		}
	}
	return found
}

func (p *Preferences) resolved(ctx context.Context) (_ *Preferences, err error) {
	p.InterfaceEffective, err = effective(ctx, p.Interface, p.InterfaceDefault)
	return p, err
}

func current(ctx context.Context) (*Preferences, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, scan, preferencesQuery, scope.UserID)
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = initial()
	}
	return found.resolved(ctx)
}

func save(ctx context.Context, wanted update) (*Preferences, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := wanted.tidy(ctx); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var next *Preferences
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		next, err = database.First(ctx, tx, scan, preferencesQuery+" FOR UPDATE OF u, p", scope.UserID)
		if err != nil {
			return err
		}
		if next == nil {
			return fault.New(fault.NotFound, "", "user was not found")
		}
		wanted.apply(next)
		return next.store(ctx, tx, scope.UserID)
	})
	if err != nil {
		return nil, err
	}
	return next.resolved(ctx)
}

func (u *update) tidy(ctx context.Context) error {
	var problems fault.Problems
	if locale := u.Locale.Value; locale != nil && !slices.Contains(locales, *locale) {
		problems.Check("locale", "must be one of "+strings.Join(locales, ", "))
	}
	if plugin := u.Interface.Value; plugin != nil && *plugin != coreInterface {
		if err := checkInterface(ctx, *plugin, &problems); err != nil {
			return err
		}
	}
	if u.Navigation != nil {
		u.Navigation.tidy(&problems)
	}
	if u.Keybindings != nil {
		*u.Keybindings = u.Keybindings.tidy(&problems)
	}
	return problems.Failure("invalid preferences")
}

func (n *Navigation) tidy(problems *fault.Problems) {
	n.Order = tidyItems("navigation.order", n.Order, problems)
	n.Hidden = tidyItems("navigation.hidden", n.Hidden, problems)
	if n.Home == nil {
		return
	}
	home := strings.TrimSpace(*n.Home)
	if n.Home = &home; home == "" {
		n.Home = nil
		return
	}
	if !strings.HasPrefix(home, "/") || strings.HasPrefix(home, "//") || strings.Contains(home, `\`) || strings.Contains(home, "://") ||
		len(home) > longestHome || len(strings.Fields(home)) != 1 {
		problems.Check("navigation.home", "must be an internal path starting with /")
	}
}

func tidyItems(path string, items []string, problems *fault.Problems) []string {
	if len(items) > mostItems {
		problems.Check(path, fmt.Sprintf("must have at most %d items", mostItems))
		return nil
	}
	kept := []string{}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if !itemShape.MatchString(item) {
			problems.Check(path, "contains an invalid item key")
			return nil
		}
		if !slices.Contains(kept, item) {
			kept = append(kept, item)
		}
	}
	return kept
}

func (u *update) apply(next *Preferences) {
	if u.Shortcuts != nil {
		next.Shortcuts = *u.Shortcuts
	}
	if u.Keybindings != nil {
		next.Keybindings = *u.Keybindings
	}
	if u.Locale.Set {
		next.Locale = u.Locale.Value
	}
	if u.Navigation != nil {
		next.Navigation = savedMenu{u.Navigation.Order, u.Navigation.Hidden, u.Navigation.Home}
	}
	if u.Interface.Set {
		next.Interface = u.Interface.Value
	}
}

func (p *Preferences) store(ctx context.Context, tx *database.Tx, user string) error {
	keybindings, err := database.JSON(p.Keybindings)
	if err != nil {
		return err
	}
	menu, err := database.JSON(p.Navigation)
	if err != nil {
		return err
	}
	now := clock.Now()
	_, err = database.Exec(ctx, tx, "INSERT INTO user_preferences (user_id, keyboard_shortcuts, keybindings, navigation, ui_plugin, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?) AS new ON DUPLICATE KEY UPDATE keyboard_shortcuts = new.keyboard_shortcuts, keybindings = new.keybindings, navigation = new.navigation, ui_plugin = new.ui_plugin, updated_at = new.updated_at",
		user, p.Shortcuts, keybindings, menu, p.Interface, now, now)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE users SET locale = ? WHERE id = ?", p.Locale, user)
	return err
}
