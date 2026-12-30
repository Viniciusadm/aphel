package timeline

import (
	"context"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/field"
	"aphel/files"
	"aphel/module"
)

const longestCursor = 512

var Contract = module.Contract{Name: "timeline", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "timeline.source", Kind: module.ExtensionPointKey, Description: "Owner-authorized timeline sources"},
	{Key: "timeline.kind", Kind: module.ExtensionPointKey, Description: "Open timeline kinds and localized labels"},
}}

type Kind struct {
	Key            string
	Labels         field.Labels
	Events         []string
	Prefixes       []string
	HiddenPrefixes []string
}

var (
	kindShape = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)
	itemShape = regexp.MustCompile(`^[A-Za-z0-9:_.-]+$`)
)

func ValidKind(key string) bool { return kindShape.MatchString(key) }

type Cursor struct {
	At   time.Time
	Item string
}

func (c Cursor) Encode() string {
	return hex.EncodeToString(fmt.Appendf(nil, "%d|%s", c.At.UnixMicro(), c.Item))
}

func DecodeCursor(written string) *Cursor {
	if written == "" || len(written) > longestCursor {
		return nil
	}
	content, err := hex.DecodeString(written)
	if err != nil {
		return nil
	}
	moment, item, found := strings.Cut(string(content), "|")
	micros, err := strconv.ParseInt(moment, 10, 64)
	if !found || err != nil || !itemShape.MatchString(item) {
		return nil
	}
	return &Cursor{At: time.UnixMicro(micros).UTC(), Item: item}
}

func (c *Cursor) Before(s *database.Statement, moment, id, prefix string) {
	if c == nil {
		return
	}
	s.Add(" AND ("+moment+" < ? OR ("+moment+" = ? AND CONCAT('"+prefix+"', "+id+") < ?))", c.At, c.At, c.Item)
}

type Request struct {
	Subject change.Ref
	Kinds   []string
	Cursor  *Cursor
	Limit   int
}

func (r *Request) Wants(kind string) bool { return slices.Contains(r.Kinds, kind) }

type LinkedRecord struct {
	Type  string  `json:"record_type"`
	ID    string  `json:"record_id"`
	Title *string `json:"title"`
}

type Entry struct {
	ID         string
	Kind       string
	OccurredAt time.Time
	Actor      *files.User
	Title      string
	Body       *string
	Record     *LinkedRecord
	Metadata   any
}

type Source struct {
	Key     string
	Kinds   []Kind
	Entries func(ctx context.Context, request *Request) ([]Entry, error)
}

type EventExtension struct {
	Restrict func(ctx context.Context, s *database.Statement, request *Request) error
	Enrich   func(ctx context.Context, entries []Entry) error
}

type EventScope func(ctx context.Context, s *database.Statement, subject change.Ref) error
