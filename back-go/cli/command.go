package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

type Reach int

const (
	Anywhere Reach = iota
	OneCompany
	OneTenant
	ManyTenants
	AllOrOne
)

type Runner func(ctx context.Context, call *Call) error

type Command struct {
	Name      string
	About     string
	Arguments []string
	Required  []string
	Reach     Reach
	Offline   bool
	Prepare   func(flags *flag.FlagSet) Runner
}

func Plain(run Runner) func(*flag.FlagSet) Runner {
	return func(*flag.FlagSet) Runner { return run }
}

var ErrReported = errors.New("the command failed (details above)")

type usageError struct{ message string }

func (u *usageError) Error() string { return u.message }

func misused(format string, arguments ...any) error {
	return &usageError{fmt.Sprintf(format, arguments...)}
}

func Misused(err error) bool {
	var wrong *usageError
	return errors.As(err, &wrong)
}

type Texts []string

func (t *Texts) String() string { return strings.Join(*t, ", ") }

func (t *Texts) Set(value string) error {
	*t = append(*t, value)
	return nil
}

func (c *Command) usage(flags *flag.FlagSet) string {
	var written strings.Builder
	fmt.Fprintf(&written, "%s\n\nUsage: aphel %s [options]", c.About, c.Name)
	for _, name := range c.Arguments {
		written.WriteString(" " + name)
	}
	written.WriteString("\n\nOptions:\n")
	flags.VisitAll(func(one *flag.Flag) {
		fmt.Fprintf(&written, "  --%-24s %s", one.Name, one.Usage)
		if one.DefValue != "" && one.DefValue != "false" {
			fmt.Fprintf(&written, " [default: %s]", one.DefValue)
		}
		written.WriteString("\n")
	})
	return written.String()
}

type parsed struct {
	run       Runner
	arguments []string
	tenant    string
	help      string
}

func (c *Command) parse(tenant string, given []string) (*parsed, error) {
	flags := flag.NewFlagSet(c.Name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	found := &parsed{}
	flags.StringVar(&found.tenant, "tenant", tenant, "Tenant to act on when CONTROL_DATABASE_URL is set")
	found.run = c.Prepare(flags)
	for {
		err := flags.Parse(given)
		if errors.Is(err, flag.ErrHelp) {
			found.help = c.usage(flags)
			return found, nil
		}
		if err != nil {
			return nil, misused("%s", err)
		}
		rest := flags.Args()
		if len(rest) == 0 {
			break
		}
		found.arguments, given = append(found.arguments, rest[0]), rest[1:]
	}
	return found, c.check(flags, found.arguments)
}

func (c *Command) check(flags *flag.FlagSet, arguments []string) error {
	needed := 0
	for _, name := range c.Arguments {
		if strings.HasPrefix(name, "<") {
			needed++
		}
	}
	if len(arguments) < needed {
		return misused("missing argument %s", c.Arguments[len(arguments)])
	}
	if len(arguments) > len(c.Arguments) {
		return misused("unexpected argument %q", arguments[len(c.Arguments)])
	}
	given := map[string]bool{}
	flags.Visit(func(one *flag.Flag) { given[one.Name] = true })
	for _, name := range c.Required {
		if !given[name] {
			return misused("missing option --%s", name)
		}
	}
	return nil
}
