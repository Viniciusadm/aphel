package messaging

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/fault"
	"aphel/record"
	"aphel/records"
)

const mostLinks = 20

func without(from, others []change.Ref) []change.Ref {
	return slices.DeleteFunc(slices.Clone(from), func(subject change.Ref) bool { return slices.Contains(others, subject) })
}

func mutate(ctx context.Context, id, event string, alter func(found *conversation) []change.Field) (*conversation, error) {
	var found *conversation
	err := transact(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		if found, err = lockedConversation(ctx, tx, id); err != nil {
			return err
		}
		if found == nil {
			return noConversation()
		}
		before := found.links
		changes := alter(found)
		if len(changes) == 0 {
			return nil
		}
		if err := saveConversation(ctx, tx, found); err != nil {
			return err
		}
		for _, subject := range without(before, found.links) {
			if err := removeLink(ctx, tx, id, subject); err != nil {
				return err
			}
		}
		for _, subject := range without(found.links, before) {
			if _, err := addLink(ctx, tx, id, subject); err != nil {
				return err
			}
		}
		payload := found.payload()
		payload["changes"] = changes
		return found.announce(ctx, tx, event, payload, append(changes, found.identity())...)
	})
	return found, err
}

func changing(ctx context.Context, id, event string, alter func(found *conversation) []change.Field) (*Summary, error) {
	found, err := mutate(ctx, id, event, alter)
	if err != nil {
		return nil, err
	}
	return found.shown(ctx)
}

func assign(ctx context.Context, id string, request AssignRequest) (*Summary, error) {
	found, err := reachable(ctx, canReply, id)
	if err != nil {
		return nil, err
	}
	assignee := (*string)(request.UserID)
	if assignee != nil {
		scope, err := scopeOf(ctx, *assignee)
		if err != nil {
			return nil, err
		}
		if scope == nil || !scope.Has(canView) {
			return nil, refused(codeInvalidAssignee, "the user must be an active member with access to the inbox",
				fault.Violation{Field: "user_id", Message: "usuário sem acesso à caixa de entrada"})
		}
	}
	return changing(ctx, found.id, eventAssigned, func(found *conversation) []change.Field {
		if same(found.assignee, assignee) {
			return nil
		}
		changed := change.Field{Field: "assignee_user_id", Old: found.assignee, New: assignee}
		found.assignee = assignee
		return []change.Field{changed}
	})
}

func takeOver(ctx context.Context, id string) (*Summary, error) {
	found, err := reachable(ctx, canReply, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return changing(ctx, found.id, messaging.EventReleased, func(found *conversation) (changes []change.Field) {
		if found.handler != nil {
			changes = append(changes, change.Field{Field: "handler", Old: *found.handler})
			found.handler = nil
		}
		if found.assignee == nil && !scope.IsSystem() {
			found.assignee = &scope.UserID
			changes = append(changes, change.Field{Field: "assignee_user_id", New: scope.UserID})
		}
		return changes
	})
}

func changeStatus(ctx context.Context, id string, request StatusRequest) (*Summary, error) {
	found, err := reachable(ctx, canReply, id)
	if err != nil {
		return nil, err
	}
	return changing(ctx, found.id, eventStatus, func(found *conversation) []change.Field {
		if found.status == request.Status {
			return nil
		}
		changed := change.Field{Field: "status", Old: found.status, New: request.Status}
		if found.status = request.Status; found.status == resolved {
			found.unread = 0
		}
		return []change.Field{changed}
	})
}

func (r *LinkRequest) subjects(problems *fault.Problems) []change.Ref {
	wanted := []change.Ref{}
	for index, target := range r.Links {
		subject := change.Ref{Type: strings.TrimSpace(target.RecordType), ID: string(target.RecordID)}
		switch {
		case !record.ValidType(subject.Type):
			problems.Check(fmt.Sprintf("links.%d.record_type", index), "tipo de registro inválido")
		case !slices.Contains(wanted, subject):
			wanted = append(wanted, subject)
		}
	}
	if len(wanted) > mostLinks {
		problems.Check("links", fmt.Sprintf("até %d vínculos por conversa", mostLinks))
	}
	return wanted
}

func linkRecords(ctx context.Context, id string, request LinkRequest) (*Summary, error) {
	current, err := reachable(ctx, canReply, id)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	wanted := request.subjects(&problems)
	changed := append(without(current.links, wanted), without(wanted, current.links)...)
	labels, err := records.LabelsOf(ctx, changed)
	if err != nil {
		return nil, err
	}
	for _, subject := range changed {
		if _, readable := labels[subject]; !readable {
			problems.Check("links."+subject.Type, "registro inexistente ou sem acesso")
		}
	}
	if len(problems) > 0 {
		return nil, refused(codeRecordInaccessible, "the record does not exist or the user cannot read it", problems...)
	}
	return changing(ctx, current.id, eventLinked, func(found *conversation) []change.Field {
		if slices.Equal(found.links, wanted) {
			return nil
		}
		relinked := change.Field{Field: "links", Old: linksOf(found.links), New: linksOf(wanted)}
		found.links = wanted
		return []change.Field{relinked}
	})
}

type links struct{}

func (links) Link(ctx context.Context, conversationID string, subject change.Ref) (added bool, err error) {
	_, err = mutate(ctx, conversationID, eventLinked, func(found *conversation) []change.Field {
		if added = !slices.Contains(found.links, subject); !added {
			return nil
		}
		linked := append(slices.Clone(found.links), subject)
		relinked := change.Field{Field: "links", Old: linksOf(found.links), New: linksOf(linked)}
		found.links = linked
		return []change.Field{relinked}
	})
	return added, err
}
