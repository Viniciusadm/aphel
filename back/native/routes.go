package native

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/merges"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

type Request[T any] interface {
	*T
	Input(entity *record.Entity) *records.Input
}

type Collection struct {
	Path    string
	Param   string
	Kind    string
	Missing func() error
	Plain   bool

	Embedded []string
}

func Routes[T any, R Request[T]](r *httpapi.Group, c Collection) {
	one := c.Path + "/{" + c.Param + "}"
	r.Get(c.Path, c.list)
	r.Get(one, c.get)
	r.Post(c.Path, func(w http.ResponseWriter, r *http.Request) error {
		input, err := inputFrom[T, R](w, r, c.Kind)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(c.create(r.Context(), input))
	})
	r.Patch(one, func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		input, err := inputFrom[T, R](w, r, c.Kind)
		if err != nil {
			return err
		}
		input.Expected = expected
		return httpapi.Respond(w, http.StatusOK)(c.change(r, func(ctx context.Context, entity *record.Entity, id string) error {
			return records.Update(ctx, entity, id, input)
		}))
	})
	r.Delete(one, func(w http.ResponseWriter, r *http.Request) error {
		entity, err := EntityOf(r.Context(), c.Kind)
		if err == nil {
			err = records.Delete(r.Context(), entity, r.PathValue(c.Param))
		}
		return httpapi.Done(w, err)
	})
	if c.Plain {
		return
	}
	for action, archived := range map[string]bool{"/archive": true, "/unarchive": false} {
		r.Post(one+action, func(w http.ResponseWriter, r *http.Request) error {
			return httpapi.Respond(w, http.StatusOK)(c.change(r, func(ctx context.Context, entity *record.Entity, id string) error {
				return records.SetArchived(ctx, entity, id, archived)
			}))
		})
	}
}

func Body[T any, R Request[T]](entity *record.Entity, content json.RawMessage) (*records.Input, error) {
	var request T
	if err := payload.DecodeValues(content, &request, "field values"); err != nil {
		return nil, err
	}
	return R(&request).Input(entity), nil
}

func Author(ctx context.Context, draft *record.Draft, _ []change.Field) map[string]any {
	if draft.Mode == record.Updating {
		return nil
	}
	return map[string]any{"created_by": records.Creator(ctx)}
}

func EntityOf(ctx context.Context, kind string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(kind)
}

func inputFrom[T any, R Request[T]](w http.ResponseWriter, r *http.Request, kind string) (*records.Input, error) {
	request, err := httpapi.Body[T](w, r)
	if err != nil {
		return nil, err
	}
	entity, err := EntityOf(r.Context(), kind)
	if err != nil {
		return nil, err
	}
	return R(&request).Input(entity), nil
}

func (c *Collection) includes(r *http.Request) (*records.Includes, error) {
	if c.Embedded == nil {
		return records.IncludesOf(r, c.Kind)
	}
	for name := range strings.SplitSeq(r.URL.Query().Get("include"), ",") {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(c.Embedded, name) {
			return nil, fault.Field("invalid include", "include", name+" is not available; allowed: "+strings.Join(c.Embedded, ", "))
		}
	}
	return &records.Includes{}, nil
}

func (c *Collection) list(w http.ResponseWriter, r *http.Request) error {
	wanted, page, err := query.FromRequest(r)
	if err != nil {
		return err
	}
	includes, err := c.includes(r)
	if err != nil {
		return err
	}
	items, total, err := records.RoutedRows(r.Context(), c.Kind, wanted)
	if err == nil {
		err = includes.Enrich(r.Context(), items)
	}
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, items)
}

func (c *Collection) get(w http.ResponseWriter, r *http.Request) error {
	includes, err := c.includes(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	item, err := Visible(ctx, c.Kind, r.PathValue(c.Param))
	if err == nil && item == nil {
		item, err = c.survivor(ctx, r.PathValue(c.Param))
	}
	if err == nil && item == nil {
		err = c.Missing()
	}
	if err != nil {
		return err
	}
	items := []record.Values{item}
	if err := includes.Enrich(ctx, items); err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, item)
}

func (c *Collection) survivor(ctx context.Context, id string) (record.Values, error) {
	if c.Plain {
		return nil, nil
	}
	survivor, err := merges.SurvivorOf(ctx, c.Kind, id)
	if err != nil || survivor == "" {
		return nil, err
	}
	return Visible(ctx, c.Kind, survivor)
}

func Visible(ctx context.Context, kind, written string) (record.Values, error) {
	entity, err := EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	if err := access.Require(ctx, entity.Read); err != nil {
		return nil, err
	}
	id, _ := clock.ParseID(written)
	return records.LoadRouted(ctx, entity, id)
}

func (c *Collection) create(ctx context.Context, input *records.Input) (record.Values, error) {
	entity, err := EntityOf(ctx, c.Kind)
	if err != nil {
		return nil, err
	}
	id, err := records.Create(ctx, entity, input)
	if err != nil {
		return nil, err
	}
	item, err := c.reload(ctx, entity, id)
	if err != nil {
		return nil, err
	}
	if c.Plain {
		return item, nil
	}
	item["possible_duplicates"], err = merges.PossibleDuplicates(ctx, c.Kind, id)
	return item, err
}

func (c *Collection) change(r *http.Request, apply func(ctx context.Context, entity *record.Entity, id string) error) (record.Values, error) {
	ctx := r.Context()
	entity, err := EntityOf(ctx, c.Kind)
	if err != nil {
		return nil, err
	}
	if err := apply(ctx, entity, r.PathValue(c.Param)); err != nil {
		return nil, err
	}
	id, _ := clock.ParseID(r.PathValue(c.Param))
	return c.reload(ctx, entity, id)
}

func (c *Collection) reload(ctx context.Context, entity *record.Entity, id string) (record.Values, error) {
	items, err := records.Routed(ctx, entity, []string{id})
	if err == nil && len(items) == 0 {
		err = c.Missing()
	}
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

func Changeable(ctx context.Context, entity *record.Entity, permission access.Permission, written string, missing func() error) (*record.Snapshot, error) {
	id, valid := clock.ParseID(written)
	for _, needed := range []struct {
		permission access.Permission
		refused    error
	}{
		{entity.Read, missing()},
		{permission, fault.New(fault.Forbidden, access.CodePermissionDenied, "you are not allowed to change this record")},
	} {
		if err := access.Require(ctx, needed.permission); err != nil {
			return nil, err
		}
		if !valid {
			return nil, missing()
		}
		if allowed, err := query.Allows(ctx, entity, needed.permission, id); err != nil {
			return nil, err
		} else if !allowed {
			return nil, needed.refused
		}
	}
	found, err := records.Read(ctx, entity, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}
