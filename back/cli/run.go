package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"aphel/config"
	"aphel/fault"
	"aphel/module"
	"aphel/version"
)

const defaultCommand = "serve"

type Program struct {
	App      *module.App
	Commands []Command
	Output   io.Writer
}

func (p *Program) find(name string) *Command {
	for index := range p.Commands {
		if p.Commands[index].Name == name {
			return &p.Commands[index]
		}
	}
	return nil
}

func (p *Program) list(prefix string) string {
	var written strings.Builder
	written.WriteString("Aphel backend\n\nUsage: aphel [command] [options]\n\nCommands:\n")
	for _, command := range p.Commands {
		if strings.HasPrefix(command.Name, prefix) {
			fmt.Fprintf(&written, "  %-26s %s\n", command.Name, command.About)
		}
	}
	return written.String()
}

func globals(given []string) (tenant string, rest []string, err error) {
	for len(given) > 0 {
		value, attached := strings.CutPrefix(given[0], "--tenant=")
		switch {
		case attached:
			tenant, given = value, given[1:]
		case given[0] == "--tenant" && len(given) > 1:
			tenant, given = given[1], given[2:]
		case given[0] == "--tenant":
			return "", nil, misused("missing value of --tenant")
		default:
			return tenant, given, nil
		}
	}
	return tenant, nil, nil
}

func (p *Program) choose(given []string) (*Command, []string, error) {
	if len(given) == 0 || strings.HasPrefix(given[0], "-") {
		return p.find(defaultCommand), given, nil
	}
	if len(given) > 1 {
		if known := p.find(given[0] + " " + given[1]); known != nil {
			return known, given[2:], nil
		}
	}
	if known := p.find(given[0]); known != nil {
		return known, given[1:], nil
	}
	if slices.ContainsFunc(p.Commands, func(one Command) bool { return strings.HasPrefix(one.Name, given[0]+" ") }) {
		return nil, nil, misused("choose what to do:\n\n%s", p.list(given[0]+" "))
	}
	return nil, nil, misused("unknown command %q", given[0])
}

func (p *Program) Run(ctx context.Context, given []string) error {
	tenant, given, err := globals(given)
	if err != nil {
		return err
	}
	if len(given) > 0 {
		switch given[0] {
		case "-h", "--help", "help":
			fmt.Fprint(p.Output, p.list(""))
			return nil
		case "-V", "--version":
			fmt.Fprintln(p.Output, "aphel", version.Current)
			return nil
		}
	}
	command, given, err := p.choose(given)
	if err != nil {
		return err
	}
	chosen, err := command.parse(tenant, given)
	if err != nil {
		return err
	}
	if chosen.help != "" {
		fmt.Fprint(p.Output, chosen.help)
		return nil
	}
	call := &Call{App: p.App, Arguments: chosen.arguments, Tenant: chosen.tenant, Output: p.Output}
	if command.Offline {
		return chosen.run(ctx, call)
	}
	Prepare(ctx)
	if call.Settings, err = config.FromEnvironment(); err != nil {
		return err
	}
	if err := command.admit(call); err != nil {
		return err
	}
	defer call.close()
	return chosen.run(ctx, call)
}

func (c *Command) admit(call *Call) error {
	refuse := func(format string, arguments ...any) error {
		return fault.Newf(fault.Configuration, "", format, arguments...)
	}
	word, _, _ := strings.Cut(c.Name, " ")
	switch {
	case !call.Settings.MultiTenant() && call.Tenant != "":
		return refuse("--tenant needs CONTROL_DATABASE_URL")
	case !call.Settings.MultiTenant() && c.Reach == ManyTenants:
		return refuse("`%s` needs CONTROL_DATABASE_URL", c.Name)
	case !call.Settings.MultiTenant() || c.Reach == AllOrOne:
		return nil
	case call.Tenant != "" && c.Reach != OneTenant:
		return refuse("--tenant does not apply to `%s`", word)
	case call.Tenant == "" && c.Reach == OneTenant:
		return refuse("`%s` acts on one tenant: pass --tenant <slug>", word)
	case c.Reach == OneCompany:
		return refuse("`%s` works on a single-company installation; use `aphel tenants` with CONTROL_DATABASE_URL", word)
	}
	return nil
}
