package access

import (
	"database/sql/driver"
	"slices"
	"strings"
)

type Permission string

const (
	SettingsManage Permission = "settings.manage"
	UsersManage    Permission = "users.manage"
	AuditRead      Permission = "audit.read"
	SystemManage   Permission = "system.manage"
	PrivacyManage  Permission = "privacy.manage"
	RecordsShare   Permission = "records.share"
)

const maxPermissionLength = 100

func (p Permission) Valid() bool {
	segments := strings.Split(string(p), ".")
	return len(p) <= maxPermissionLength && len(segments) >= 2 && !slices.ContainsFunc(segments, func(segment string) bool {
		return segment == "" || strings.Trim(segment, "abcdefghijklmnopqrstuvwxyz0123456789_") != ""
	})
}

func (p Permission) action() string { return string(p[strings.LastIndexByte(string(p), '.')+1:]) }

func (p Permission) shares() Shares {
	switch p.action() {
	case "read", "export":
		return SharedToRead
	case "update", "archive":
		return SharedToEdit
	}
	return NotShared
}

type Level string

const (
	View   Level = "view"
	Edit   Level = "edit"
	Manage Level = "manage"
)

func (p Permission) Level() Level {
	action := p.action()
	switch {
	case action == "read" || action == "view" || action == "list":
		return View
	case action == "delete" || action == "export" || action == "admin" || action == "manage" || strings.HasPrefix(action, "manage_"):
		return Manage
	}
	return Edit
}

type Definition struct {
	Permission   Permission
	RecordScoped bool
	Level        Level
	Label        *string
	Description  *string
	Area         *string
	Needs        []Permission
	Roles        []string
	Reach        Reach
}

type Reach int

const (
	Own Reach = iota + 1
	Team
	Organization
)

var reaches = []string{Own: "own", Team: "team", Organization: "organization"}

func (r Reach) String() string { return reaches[r] }

func (r Reach) Value() (driver.Value, error) { return r.String(), nil }

func ParseReach(value string) (Reach, bool) {
	found := slices.Index(reaches, value)
	return Reach(found), found > 0
}

type Grant struct {
	Permission Permission
	Reach      Reach
}

func (p Permission) TokenScope() string {
	resource, action := string(p), ""
	if cut := strings.LastIndexByte(resource, '.'); cut >= 0 {
		resource, action = resource[:cut], resource[cut+1:]
	}
	if action == "read" {
		return resource + ":read"
	}
	return resource + ":write"
}
