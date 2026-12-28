package tenancy

import "strings"

const (
	provisioning = "provisioning"
	Active       = "active"
	Suspended    = "suspended"
	deleting     = "deleting"

	longestHost = 253
)

type Tenant struct {
	ID       string
	Slug     string
	Name     string
	Database string
	Status   string
	Plugins  bool
}

func (t *Tenant) active() bool { return t.Status == Active }

func (t *Tenant) servedBy(other *Tenant) bool {
	return other != nil && t.ID == other.ID && t.Database == other.Database && t.active() && other.active()
}

func NormalizeHost(written string) (string, bool) {
	host := strings.TrimSpace(written)
	if strings.HasPrefix(host, "[") {
		end := strings.IndexByte(host, ']')
		if end < 0 {
			return "", false
		}
		host = host[:end+1]
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	host = strings.ToLower(strings.TrimRight(host, "."))
	valid := host != "" && len(host) <= longestHost && strings.Trim(host, "abcdefghijklmnopqrstuvwxyz0123456789-.[]:") == ""
	return host, valid
}
