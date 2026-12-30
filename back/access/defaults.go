package access

import "slices"

const (
	ManagerRole = "manager"
	MemberRole  = "member"
)

func (d Definition) GrantedTo(role string) (Reach, bool) {
	if !slices.Contains(d.Roles, role) {
		return 0, false
	}
	switch {
	case !d.RecordScoped || role == AdminRole || d.Reach == Organization:
		return Organization, true
	case role == ManagerRole || d.Reach == Team:
		return Team, true
	}
	return Own, true
}

func (d Definition) Initial(role string) (Reach, bool) {
	switch {
	case role == AdminRole:
		return Organization, true
	case len(d.Roles) > 0:
		return d.GrantedTo(role)
	case !d.RecordScoped:
		return 0, false
	case role == ManagerRole:
		return Team, true
	}
	return Own, d.Permission.action() != "export"
}
