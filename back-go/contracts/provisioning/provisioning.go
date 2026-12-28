package provisioning

import (
	"context"
	"encoding/json"
	"fmt"

	"aphel/module"
)

const MostSuffixes = 9

type Mode string

const (
	Seed    Mode = "seed"
	Managed Mode = "managed"
)

func (Mode) Choices() []string { return []string{"seed", "managed"} }

type Conflict string

const (
	Fail   Conflict = "fail"
	Suffix Conflict = "suffix"
	Adopt  Conflict = "adopt"
)

func (Conflict) Choices() []string { return []string{"fail", "suffix", "adopt"} }

type Existing struct {
	ID      string
	Applied json.RawMessage
}

type Request struct {
	Pack     string
	Key      string
	Target   string
	Mode     Mode
	Data     json.RawMessage
	Unique   string
	Conflict Conflict
	Existing *Existing
}

type Action string

const (
	Created     Action = "created"
	Updated     Action = "updated"
	Kept        Action = "kept"
	UserChanged Action = "user_changed"
	Removed     Action = "removed_by_user"
	Adopted     Action = "adopted"
)

type Outcome struct {
	Action  Action
	ID      string
	Applied json.RawMessage
}

type Provisioner struct {
	Kind  string
	Apply func(ctx context.Context, request *Request) (*Outcome, error)
}

func Find(ctx context.Context, kind string) (*Provisioner, error) {
	declared, err := module.Extensions[*Provisioner](ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range declared {
		if known.Kind == kind {
			return known, nil
		}
	}
	return nil, nil
}

func Suffixed(value string, attempt int) string { return fmt.Sprintf("%s-%d", value, attempt) }
