package dashboard

import (
	"slices"

	"aphel/access"
	"aphel/query"
)

type SubjectKind string

const (
	UserSubject SubjectKind = "user"
	TeamSubject SubjectKind = "team"
)

func (SubjectKind) Choices() []string { return []string{"user", "team"} }

type SubjectRef struct {
	Kind SubjectKind `json:"type"`
	ID   string      `json:"id"`
}

type User struct {
	ID   string
	Name string
}

type Team struct {
	ID      string
	Name    string
	Members []string
}

type Directory struct {
	Users []User
	Teams []Team
}

type Options struct {
	Reach access.Reach
	Directory
}

type Subject struct {
	SubjectRef
	Name    string
	Members []string
}

func (s *Subject) Filter() *query.Filter {
	if s.Kind == UserSubject {
		return query.Where("owner_id", "eq", s.ID)
	}
	return query.Where("owner_team", "in", []any{s.ID})
}

func widest(scope *access.Scope, permissions []access.Permission) access.Reach {
	reach := access.Own
	for _, permission := range permissions {
		if found, granted := scope.ReachOf(permission); granted && found > reach {
			reach = found
		}
	}
	return reach
}

func (d *Directory) own(scope *access.Scope) User {
	for _, user := range d.Users {
		if user.ID == scope.UserID {
			return user
		}
	}
	return User{ID: scope.UserID}
}

func Visible(scope *access.Scope, permissions []access.Permission, directory Directory) Options {
	reach := widest(scope, permissions)
	switch reach {
	case access.Organization:
		return Options{reach, directory}
	case access.Team:
		seen := Directory{Users: []User{directory.own(scope)}}
		for _, team := range directory.Teams {
			if slices.Contains(scope.TeamIDs, team.ID) {
				seen.Teams = append(seen.Teams, team)
			}
		}
		for _, user := range directory.Users {
			inTeam := func(team Team) bool { return slices.Contains(team.Members, user.ID) }
			if user.ID != scope.UserID && slices.ContainsFunc(seen.Teams, inTeam) {
				seen.Users = append(seen.Users, user)
			}
		}
		return Options{reach, seen}
	}
	return Options{reach, Directory{Users: []User{directory.own(scope)}}}
}

func (o *Options) Resolve(wanted SubjectRef) *Subject {
	if wanted.Kind == UserSubject {
		for _, user := range o.Users {
			if user.ID == wanted.ID {
				return &Subject{wanted, user.Name, []string{user.ID}}
			}
		}
		return nil
	}
	for _, team := range o.Teams {
		if team.ID == wanted.ID {
			return &Subject{wanted, team.Name, team.Members}
		}
	}
	return nil
}
