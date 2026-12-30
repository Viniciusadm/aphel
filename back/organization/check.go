package organization

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"aphel/fault"
	"aphel/module"
)

type Violation = fault.Violation

const (
	largestUpload     = 4096
	mostRedirectHosts = 10
	largestLimit      = 100_000
	longestWindow     = 3600

	pathProblem = "must be / or a single lowercase segment such as %s (letters, digits and hyphens), other than /api and /_aphel"
)

var mailSecurity = []string{"none", "tls", "starttls"}

func (c *Config) Check(ctx context.Context) (fault.Problems, error) {
	var problems fault.Problems
	if c.PublicBaseURL != nil && !is(*c.PublicBaseURL, tidyBaseURL) {
		problems.Check("public_base_url", "must be an http(s) address without path suffixes such as ? or #")
	}
	c.checkMounts(&problems)
	problems.Check("max_upload_mb", between(c.MaxUploadMB, 1, largestUpload))
	c.Storage.Check(&problems)
	problems.Check("api_tokens.limit", between(uint64(c.Tokens.Limit), 1, largestLimit))
	problems.Check("api_tokens.window_secs", between(c.Tokens.Window, 1, longestWindow))
	extensions, err := module.Extensions[ConfigExtension](ctx)
	if err != nil {
		return nil, err
	}
	for _, extension := range extensions {
		problems = append(problems, extension.Check(c.Extensions)...)
	}
	c.Mail.check(&problems)
	return problems, nil
}

func between(value, least, most uint64) string {
	if value < least || value > most {
		return fmt.Sprintf("must be between %d and %d", least, most)
	}
	return ""
}

func (c *Config) checkMounts(problems *fault.Problems) {
	site := c.Mounts.Site
	if !is(c.Mounts.App.BasePath, tidyPath) {
		problems.Check("mounts.app.base_path", fmt.Sprintf(pathProblem, "/app"))
	}
	if !is(site.BasePath, tidyPath) {
		problems.Check("mounts.site.base_path", fmt.Sprintf(pathProblem, "/s"))
	}
	if site.Host != nil && !is(*site.Host, tidyHost) {
		problems.Check("mounts.site.host", "must be a host name such as www.example.com, optionally with a port")
	}
	if len(site.RedirectHosts) > 0 && site.Host == nil {
		problems.Check("mounts.site.redirect_hosts", "need the site to have its own host")
	}
	if len(site.RedirectHosts) > mostRedirectHosts {
		problems.Check("mounts.site.redirect_hosts", fmt.Sprintf("can list at most %d hosts", mostRedirectHosts))
	}
	for _, host := range site.RedirectHosts {
		if !is(host, tidyHost) || site.Host != nil && *site.Host == host || strings.Contains(c.BaseURL(), "//"+host) {
			problems.Check("mounts.site.redirect_hosts", host+" must be a host name such as example.com, other than the site and app hosts")
		}
	}
	if site.Host == nil && site.Prefix() == c.AppPrefix() {
		problems.Check("mounts.site.base_path", "must differ from the app path unless the site has its own host")
	}
}

func spaced(text string) bool { return strings.ContainsFunc(text, unicode.IsSpace) }

func (m Mail) check(problems *fault.Problems) {
	if m.Port == 0 {
		problems.Check("mail.port", "must be between 1 and 65535")
	}
	if !slices.Contains(mailSecurity, m.Security) {
		problems.Check("mail.security", "must be none, tls or starttls")
	}
	if m.Host != nil && (strings.TrimSpace(*m.Host) == "" || spaced(*m.Host) || strings.ContainsAny(*m.Host, "/@")) {
		problems.Check("mail.host", "must be an SMTP hostname or IP address")
	}
	if m.From != nil && !address(strings.TrimSpace(*m.From)) {
		problems.Check("mail.from", "must be a valid email address")
	}
	if (m.Host == nil) != (m.From == nil) {
		problems.Check("mail.from", "host and sender address must be configured together")
	}
}

func address(text string) bool {
	return strings.Contains(text, "@") && !strings.HasPrefix(text, "@") && !strings.HasSuffix(text, "@")
}
