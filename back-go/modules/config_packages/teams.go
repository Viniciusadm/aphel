package config_packages

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/administration"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
	"aphel/text"
)

const (
	teamsKey         = configuration.TeamsSection
	teamItem         = "team"
	teamReference    = "teams.team"
	mostPackageTeams = 200
	longestTeamName  = 120
)

type packageTeam struct {
	_      payload.Strict
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Parent *string `json:"parent,omitempty"`
}

var teamsSection = &portable.Section[[]packageTeam]{Name: teamsKey, Place: 5, Read: readTeams, Check: checkTeams, Steps: teamSteps}

var teamReferences = &configuration.References{
	Kind: teamReference,
	PackageKeys: func(whole *configuration.Package) []string {
		declared, _ := configuration.ParseSection[[]packageTeam](whole.Section(teamsKey))
		keys := make([]string, len(declared))
		for index, team := range declared {
			keys[index] = team.Key
		}
		return keys
	},
	Keys: func(ctx context.Context) (map[string]string, error) {
		known, err := keyedTeams(ctx)
		return known.keys, err
	},
}

type organizationTeams struct {
	teams []administration.Team
	keys  map[string]string
}

func keyedTeams(ctx context.Context) (known organizationTeams, err error) {
	stored, err := administration.AllTeams(ctx)
	if err != nil {
		return known, err
	}
	known.teams = slices.DeleteFunc(stored, func(team administration.Team) bool {
		_, valid := clock.ParseID(team.ID)
		return !valid
	})
	named := make([]configuration.Named, len(known.teams))
	for index, team := range known.teams {
		named[index] = configuration.Named{ID: team.ID, Name: team.Name}
	}
	assigned, err := itemKeys{}.Keys(ctx, teamReference)
	known.keys = make(map[string]string, len(named))
	for _, item := range configuration.AssignKeys(named, assigned) {
		known.keys[item.ID] = item.Key
	}
	return known, err
}

func (o *organizationTeams) withKey(key string) *administration.Team {
	for index := range o.teams {
		if o.keys[o.teams[index].ID] == key {
			return &o.teams[index]
		}
	}
	return nil
}

func (o *organizationTeams) parentKey(team *administration.Team) *string {
	if team.ParentID == nil {
		return nil
	}
	key, known := o.keys[*team.ParentID]
	if !known {
		return nil
	}
	return &key
}

func readTeams(ctx context.Context) (any, error) {
	known, err := keyedTeams(ctx)
	written := make([]packageTeam, len(known.teams))
	for index := range known.teams {
		team := &known.teams[index]
		written[index] = packageTeam{Key: known.keys[team.ID], Name: team.Name, Parent: known.parentKey(team)}
	}
	return written, err
}

func declaresTeam(declared []packageTeam, key string) bool {
	return slices.ContainsFunc(declared, func(team packageTeam) bool { return team.Key == key })
}

func checkTeams(ctx context.Context, _ *configuration.Package, declared []packageTeam, issues *portable.Issues) error {
	if len(declared) > mostPackageTeams {
		issues.Add("", "too_many_teams", fmt.Sprintf("a package can have at most %d teams", mostPackageTeams))
	}
	known, err := keyedTeams(ctx)
	if err != nil {
		return err
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for index, team := range declared {
		path := strconv.Itoa(index)
		issues.Key(team.Key, path+".key", keys)
		name := strings.TrimSpace(team.Name)
		switch folded := text.Fold(name); {
		case name == "" || utf8.RuneCountInString(name) > longestTeamName:
			issues.Add(path+".name", codeInvalidName, fmt.Sprintf("write a name with 1 to %d characters", longestTeamName))
		case names[folded]:
			issues.Add(path+".name", codeNameRepeated, declaredTwice)
		default:
			names[folded] = true
		}
		if parent := team.Parent; parent != nil && (*parent == team.Key || !declaresTeam(declared, *parent) && known.withKey(*parent) == nil) {
			issues.Add(path+".parent", "unknown_team", "must be the key of another team in the package or in the organization")
		}
	}
	if nestedInThemselves(declared) {
		issues.Add("", "team_cycle", "a team cannot be inside one of its own sub-teams")
	}
	return nil
}

func nestedInThemselves(declared []packageTeam) bool {
	parents := map[string]*string{}
	for _, team := range declared {
		if _, repeated := parents[team.Key]; !repeated {
			parents[team.Key] = team.Parent
		}
	}
	for _, team := range declared {
		seen := map[string]bool{}
		for above := team.Parent; above != nil; above = parents[*above] {
			if *above == team.Key || seen[*above] {
				return true
			}
			seen[*above] = true
		}
	}
	return false
}

func parentsFirst(declared []packageTeam) []packageTeam {
	ordered := make([]packageTeam, 0, len(declared))
	pending := slices.Clone(declared)
	for len(pending) > 0 {
		var waiting []packageTeam
		for _, team := range pending {
			if team.Parent == nil || declaresTeam(ordered, *team.Parent) || !declaresTeam(declared, *team.Parent) {
				ordered = append(ordered, team)
			} else {
				waiting = append(waiting, team)
			}
		}
		if len(waiting) == len(pending) {
			return append(ordered, waiting...)
		}
		pending = waiting
	}
	return ordered
}

func teamSnapshot(name string, parent *string) configuration.Snapshot {
	var above any
	if parent != nil {
		above = *parent
	}
	return configuration.Snapshot{{Name: "name", Value: name}, {Name: "parent", Value: above}}
}

func teamSteps(ctx context.Context, _ *configuration.Package, declared []packageTeam, _ time.Time) ([]portable.Step, error) {
	known, err := keyedTeams(ctx)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(declared))
	for index, team := range parentsFirst(declared) {
		steps[index] = known.step(&team)
	}
	return steps, nil
}

func (o *organizationTeams) step(team *packageTeam) portable.Step {
	current := o.withKey(team.Key)
	isNew := current == nil
	wanted := &administration.Team{ID: clock.NewID()}
	proposed := teamSnapshot(strings.TrimSpace(team.Name), team.Parent)
	var changes []configuration.Change
	if isNew {
		changes = proposed.New()
	} else {
		copied := *current
		wanted = &copied
		changes = configuration.Diff(teamSnapshot(current.Name, o.parentKey(current)), proposed)
	}
	wanted.Name = strings.TrimSpace(team.Name)
	item := configuration.NewItem(teamsKey, teamItem, team.Key, wanted.Name)
	taken := slices.ContainsFunc(o.teams, func(other administration.Team) bool {
		return o.keys[other.ID] != team.Key && text.Fold(other.Name) == text.Fold(wanted.Name)
	})
	switch {
	case taken && (isNew || current.Name != wanted.Name):
		item = item.Conflicting(changes, "team_name_taken", "the organization already has another team named "+wanted.Name, false)
	case isNew:
		item = item.Created(changes)
	default:
		item = item.Compared(changes)
	}
	return portable.Step{Item: item, Reference: teamReference, ID: wanted.ID, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		wanted.ParentID = nil
		if team.Parent != nil {
			wanted.ParentID = o.idOf(*team.Parent, run)
		}
		return administration.StoreTeam(ctx, tx, wanted, isNew)
	}}
}

func (o *organizationTeams) idOf(key string, run *configuration.Run) *string {
	if id := run.Applied.Resolved(teamReference, key); id != "" {
		return &id
	}
	if known := o.withKey(key); known != nil {
		return &known.ID
	}
	return nil
}
