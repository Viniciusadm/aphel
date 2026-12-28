package settings

import (
	"context"
	"slices"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/objects"
)

const (
	MostRelationships = mostRelationships
	MostObjects       = mostObjects
	LongestLabel      = longestLabel
	Relatable         = relatable
)

var titleTypes = []field.Type{field.Text, field.Email, field.Phone, field.URL}

func Titles(known *field.Definition) bool {
	return !known.System && known.Active && slices.Contains(titleTypes, known.Type)
}

func ValidRelationKey(key string) bool { return field.Identifier(key, longestRelationKey) }

func DescriptionProblem(text string) string { return descriptionProblem(text) }

func CreateIn(ctx context.Context, tx *database.Tx, object *objects.Object, titled bool, at time.Time) error {
	unversioned := *definitions
	unversioned.Save = seed
	return unversioned.CreateIn(ctx, tx, object, at, prepareNew(object, nil, titled))
}

func UpdateIn(ctx context.Context, tx *database.Tx, object *objects.Object, titleField string, at time.Time) error {
	object.UpdatedAt = clock.Moment{Time: at}
	if err := objects.Objects.Update(ctx, tx, object); err != nil {
		return err
	}
	if titleField != "" {
		if err := refreshTitles(ctx, tx, object, titleField); err != nil {
			return err
		}
	}
	return seed(ctx, tx, object)
}
