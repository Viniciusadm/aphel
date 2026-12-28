package payload

import (
	"errors"

	"github.com/google/uuid"
)

type UUID string

func (u *UUID) Accept(value any) error {
	text, ok := value.(string)
	if !ok {
		return errors.New("invalid type: expected a UUID string")
	}
	parsed, err := uuid.Parse(text)
	if err != nil {
		return errors.New("UUID parsing failed: " + err.Error())
	}
	*u = UUID(parsed.String())
	return nil
}
