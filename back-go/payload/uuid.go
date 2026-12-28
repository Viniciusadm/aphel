package payload

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

type UUID string

var uuidGroups = []int{8, 4, 4, 4, 12}

func (u *UUID) Accept(value any) error {
	text, ok := value.(string)
	if !ok {
		return errors.New("invalid type: expected a UUID string")
	}
	parsed, err := uuid.Parse(text)
	if err != nil {
		return errors.New("UUID parsing failed: " + UUIDProblem(text))
	}
	*u = UUID(parsed.String())
	return nil
}

func UUIDProblem(written string) string {
	for place, character := range written {
		if character != '-' && !strings.ContainsRune("0123456789abcdefABCDEF", character) {
			return fmt.Sprintf("invalid character: found `%c` at %d", character, place)
		}
	}
	groups := strings.Split(written, "-")
	switch len(groups) {
	case 1:
		return fmt.Sprintf("invalid length: found %d", len(written))
	case len(uuidGroups):
		for index, group := range groups {
			if len(group) != uuidGroups[index] {
				return fmt.Sprintf("invalid group length in group %d: expected %d, found %d", index, uuidGroups[index], len(group))
			}
		}
	}
	return fmt.Sprintf("invalid group count: expected 5, found %d", len(groups))
}
