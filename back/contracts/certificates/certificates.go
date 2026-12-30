package certificates

import (
	"context"
	"strings"

	"aphel/clock"
)

const (
	Key            = "certificates"
	Use            = "certificates.use"
	identityPrefix = "record:"
)

type Identities interface {
	Identity(ctx context.Context, kind, id, purpose string) (pem string, err error)
	Export(ctx context.Context, kind, id, purpose string) (content []byte, password string, err error)
}

func ParseIdentity(name string) (kind, id string, valid bool) {
	rest, named := strings.CutPrefix(name, identityPrefix)
	split := strings.LastIndex(rest, ":")
	if !named || split <= 0 {
		return "", "", false
	}
	id, valid = clock.ParseID(rest[split+1:])
	return rest[:split], id, valid
}
