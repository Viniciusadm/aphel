package files

import (
	"context"
	"encoding/binary"
	"strings"
	"time"

	"github.com/google/uuid"

	"aphel/clock"
	"aphel/fault"
	"aphel/organization"
	"aphel/secrets"
)

const (
	linkContext = "aphel.public_file_link.v1"
	linkPath    = "/api/v1/public/files/"
	longestLink = 7 * 24 * time.Hour
	idBytes     = 16
	linkBytes   = idBytes + 8
)

func PublicURL(ctx context.Context, file *File, lifetime time.Duration) (string, error) {
	lifetime = min(lifetime, longestLink)
	kept, err := organization.Storage(ctx)
	if err != nil {
		return "", err
	}
	signed, err := kept.SignedURL(ctx, file.StorageKey, lifetime)
	if err != nil || signed != "" {
		return signed, err
	}
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	token, err := sealLink(file.ID, clock.Now().Add(lifetime))
	return strings.TrimRight(config.BaseURL(), "/") + linkPath + token, err
}

func sealLink(id string, expires time.Time) (string, error) {
	ring, err := secrets.Installed()
	if err != nil {
		return "", err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", fault.Wrap(err, "invalid file id")
	}
	token, err := ring.Seal(binary.BigEndian.AppendUint64(parsed[:], uint64(expires.Unix())), []byte(linkContext))
	if err != nil {
		return "", fault.New(fault.Configuration, "", "APP_ENCRYPTION_KEY is not configured")
	}
	return token, nil
}

func openLink(token string, now time.Time) (id string, valid bool) {
	ring, err := secrets.Installed()
	if err != nil {
		return "", false
	}
	content, err := ring.Open(token, []byte(linkContext))
	if err != nil || len(content) < linkBytes {
		return "", false
	}
	expires := int64(binary.BigEndian.Uint64(content[idBytes:linkBytes]))
	return uuid.UUID(content[:idBytes]).String(), now.Unix() <= expires
}
