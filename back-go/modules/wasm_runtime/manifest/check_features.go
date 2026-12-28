package manifest

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/jobs"
)

const (
	mostHosts         = 20
	mostActions       = 20
	mostInputs        = 20
	mostEmits         = 50
	mostNotifications = 20
	mostWidgets       = 20
	mostSchedules     = 10
	longestFeature    = 48
	longestHost       = 253
	useCertificates   = "certificates.use"
)

func sorted[T any](entries map[string]T) iter.Seq2[string, T] {
	return func(yield func(string, T) bool) {
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			if !yield(key, entries[key]) {
				return
			}
		}
	}
}

func hostPattern(pattern string) bool {
	host := strings.TrimPrefix(pattern, "*.")
	labels := strings.Split(host, ".")
	if len(host) > longestHost || len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	return true
}

func (i *inspection) network() {
	i.check("http.allowed_hosts", atMost(len(i.HTTP.AllowedHosts), mostHosts, "hosts"))
	for index, host := range i.HTTP.AllowedHosts {
		i.refuse(!hostPattern(host), fmt.Sprintf("http.allowed_hosts[%d]", index), "must be a lowercase host name such as api.example.com or *.example.com")
	}
	for index, origin := range i.HTTP.CertificateOrigins {
		i.refuse(!ValidOrigin(origin), fmt.Sprintf("http.certificate_origins[%d]", index), "must be an exact HTTPS origin without path, credentials, query or fragment")
	}
	for index, key := range i.HTTP.SettingHosts {
		setting := i.Setting(key)
		i.refuse(setting == nil || setting.Kind != textSetting, fmt.Sprintf("http.setting_hosts[%d]", index), "must name a text setting of this plugin")
	}
	i.refuse(len(i.HTTP.CertificateOrigins) > 0 && !slices.Contains(i.Requires, useCertificates) && !slices.Contains(i.OptionalRequires, useCertificates),
		"http.certificate_origins", "needs certificates.use in requires or optional_requires")
}

func (i *inspection) actions() {
	i.check("actions", atMost(len(i.Actions), mostActions, "actions"))
	for index := range i.Actions {
		action := &i.Actions[index]
		path := fmt.Sprintf("actions[%d]", index)
		i.check(path+".key", uniqueKey(i.Actions, index, longestName, func(known *Action) string { return known.Key }))
		i.check(path+".label", sized(action.Label, longestLabel))
		i.check(path+".inputs", atMost(len(action.Inputs), mostInputs, "inputs"))
		for position := range action.Inputs {
			input := &action.Inputs[position]
			inner := fmt.Sprintf("%s.inputs[%d]", path, position)
			i.check(inner+".key", uniqueKey(action.Inputs, position, longestName, func(known *Input) string { return known.Key }))
			i.check(inner+".type", oneOf(input.Kind, inputKinds))
			i.refuse(input.Kind == SelectSetting && len(input.Options) == 0, inner+".options", "is required for select inputs")
		}
	}
}

func (i *inspection) emitted() { i.check("emits", atMost(len(i.Emits), mostEmits, "events")) }

func (i *inspection) emits() {
	for index := range i.Emits {
		path := fmt.Sprintf("emits[%d]", index)
		i.check(path+".name", uniqueKey(i.Emits, index, longestName, func(known *Emit) string { return known.Name }))
		i.check(path+".label", sized(i.Emits[index].Label, longestLabel))
	}
}

func (i *inspection) notifications() {
	i.check("notifications", atMost(len(i.Notifications), mostNotifications, "notifications"))
	for index := range i.Notifications {
		notification := &i.Notifications[index]
		path := fmt.Sprintf("notifications[%d]", index)
		i.check(path+".name", uniqueKey(i.Notifications, index, longestFeature, func(known *Notification) string { return known.Name }))
		i.check(path+".label", sized(notification.Label, longestLabel))
		unknown := slices.ContainsFunc(notification.Channels, func(channel string) bool { return !slices.Contains(Channels, channel) })
		i.refuse(unknown || len(notification.Channels) == 0, path+".channels", "must list some of "+strings.Join(Channels, ", "))
	}
}

func (i *inspection) widgets() {
	i.check("widgets", atMost(len(i.Widgets), mostWidgets, "widgets"))
	for index := range i.Widgets {
		widget := &i.Widgets[index]
		path := fmt.Sprintf("widgets[%d]", index)
		i.check(path+".name", uniqueKey(i.Widgets, index, longestFeature, func(known *Widget) string { return known.Name }))
		i.check(path+".title", sized(widget.Title, longestLabel))
		i.check(path+".size", oneOf(widget.Size, widgetSizes))
		i.refuse(!isKey(widget.Category, longestName), path+".category", "must be a lowercase key")
		_, table := widget.DefaultSettings.(map[string]any)
		i.refuse(!table, path+".default_settings", "must be a table")
		i.refuse(widget.Permission != nil && (!validPermissions([]string{*widget.Permission}) || !i.Allows(access.Permission(*widget.Permission))), path+".permission",
			"must be one of the plugin's capabilities (requires, declared permissions or its entities)")
	}
}

func (i *inspection) schedules() {
	i.check("schedules", atMost(len(i.Schedules), mostSchedules, "schedules"))
	for index := range i.Schedules {
		path := fmt.Sprintf("schedules[%d]", index)
		i.check(path+".name", uniqueKey(i.Schedules, index, longestName, func(known *Schedule) string { return known.Name }))
		_, err := jobs.ParseCron(i.Schedules[index].Cron)
		i.refuse(err != nil, path+".cron", "must be a cron expression with seconds (sec min hour day month weekday)")
	}
}

func (i *inspection) menu() {
	if visibility := i.Menu.OwnEntities; visibility != nil {
		i.check("menu.own_entities", oneOf(*visibility, []string{"visible", "hidden"}))
	}
}
