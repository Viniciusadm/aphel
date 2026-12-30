package dashboard

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/query"
)

type dataRequest struct {
	Period   dashboard.PeriodQuery
	Settings any
	User     *string
	Team     *string
	Compare  bool
}

type subjectView struct {
	dashboard.SubjectRef
	Name string `json:"name"`
}

type widgetData struct {
	Key       string                `json:"key"`
	Period    *dashboard.PeriodView `json:"period"`
	Previous  *dashboard.PeriodView `json:"previous_period"`
	Subject   *subjectView          `json:"subject"`
	Settings  map[string]any        `json:"settings"`
	Generated string                `json:"generated_at"`
	Data      any                   `json:"data"`
}

type userView struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

type teamView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Members int    `json:"member_count"`
}

type subjectsView struct {
	Scope string     `json:"scope"`
	Users []userView `json:"users"`
	Teams []teamView `json:"teams"`
}

func loadSubjects(ctx context.Context) (*dashboard.Options, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var reads []access.Permission
	for _, entity := range registry.All() {
		reads = append(reads, entity.Read)
	}
	directory, err := everyone(ctx)
	if err != nil {
		return nil, err
	}
	options := dashboard.Visible(scope, reads, directory)
	return &options, nil
}

func shownSubjects(ctx context.Context) (*subjectsView, error) {
	options, err := loadSubjects(ctx)
	if err != nil {
		return nil, err
	}
	shown := &subjectsView{options.Reach.String(), make([]userView, len(options.Users)), make([]teamView, len(options.Teams))}
	for index, user := range options.Users {
		shown.Users[index] = userView(user)
	}
	for index, team := range options.Teams {
		shown.Teams[index] = teamView{team.ID, team.Name, len(team.Members)}
	}
	return shown, nil
}

func (r *dataRequest) subject(ctx context.Context) (*dashboard.Subject, error) {
	user, team := httpapi.Trimmed(r.User), httpapi.Trimmed(r.Team)
	wanted := dashboard.SubjectRef{Kind: dashboard.UserSubject, ID: user}
	switch {
	case user == "" && team == "":
		return nil, nil
	case user != "" && team != "":
		return nil, fault.Field("invalid subject", "team_id", "use either user_id or team_id, not both")
	case team != "":
		wanted = dashboard.SubjectRef{Kind: dashboard.TeamSubject, ID: team}
	}
	options, err := loadSubjects(ctx)
	if err != nil {
		return nil, err
	}
	if found := options.Resolve(wanted); found != nil {
		return found, nil
	}
	return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "the user or team is not visible to the current user")
}

func (r *dataRequest) view(ctx context.Context, widget *dashboard.Widget) (*dashboard.View, error) {
	if _, problems := r.Period.Selection(dashboard.UsualPeriodNames); len(problems) > 0 {
		return nil, problems.Failure("invalid period")
	}
	subject, err := r.subject(ctx)
	if err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	view := &dashboard.View{Now: clock.Now(), Zone: zone, Subject: subject}
	if view.Period, err = r.Period.Resolve(dashboard.UsualPeriodNames, view.Now, zone); err != nil {
		return nil, err
	}
	if r.Compare && !widget.IgnoresPeriod {
		view.Previous = new(view.Period.Previous())
	}
	return view, nil
}

func dataOf(ctx context.Context, key string, request *dataRequest) (*widgetData, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	known, err := loadWidgets(ctx)
	if err != nil {
		return nil, err
	}
	widget := known.find(key)
	if widget == nil {
		return nil, fault.New(fault.NotFound, "widget_not_found", "widget was not found")
	}
	if allowed, err := isAvailable(ctx, scope, widget); err != nil {
		return nil, err
	} else if !allowed {
		return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission for widget "+key)
	}
	settings, problems := normalized(widget, request.Settings)
	if len(problems) > 0 {
		return nil, problems.Failure(invalidSettings)
	}
	view, err := request.view(ctx, widget)
	if err != nil {
		return nil, err
	}
	answer := &widgetData{Key: key, Previous: dashboard.ShowPeriod(view.Previous), Settings: settings, Generated: clock.Text(view.Now)}
	if !widget.IgnoresPeriod {
		answer.Period = dashboard.ShowPeriod(&view.Period)
	}
	if view.Subject != nil {
		answer.Subject = &subjectView{view.Subject.SubjectRef, view.Subject.Name}
	}
	answer.Data, err = widget.Data(ctx, view, settings)
	return answer, err
}
