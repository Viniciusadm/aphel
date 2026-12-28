package followers

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/followers"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/records"
)

const (
	manual  = "manual"
	asOwner = "owner"

	mostFollowed = 2000
)

type FollowedRecord struct {
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Title      *string `json:"title"`
	Origin     string  `json:"origin"`
	FollowedAt string  `json:"followed_at"`
}

func listFollowers(ctx context.Context, wanted followers.Subject) (*followers.Following, error) {
	subject, err := records.Accessible(ctx, wanted.RecordType, wanted.RecordID, records.Reading)
	if err != nil {
		return nil, err
	}
	return following(ctx, subject)
}

func following(ctx context.Context, subject change.Ref) (*followers.Following, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findFollowers(ctx, subject)
	if err != nil {
		return nil, err
	}
	answer := &followers.Following{RecordType: subject.Type, RecordID: subject.ID, Total: len(found), Followers: make([]followers.Follower, len(found))}
	for index, one := range found {
		answer.Followers[index] = followers.Follower{User: files.User{ID: one.userID, Name: one.name}, Origin: one.origin, FollowedAt: clock.Text(one.moment)}
		answer.Following = answer.Following || one.userID == scope.UserID
	}
	return answer, nil
}

func follow(ctx context.Context, wanted followers.Subject) (*followers.Following, error) {
	subject, err := records.Accessible(ctx, wanted.RecordType, wanted.RecordID, records.Reading)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := addFollower(ctx, subject, scope.UserID, manual, clock.Now()); err != nil {
		return nil, err
	}
	return following(ctx, subject)
}

func unfollow(ctx context.Context, wanted followers.Subject) (*followers.Following, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(wanted.RecordType)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(wanted.RecordID))
	if !valid {
		return nil, fault.New(fault.NotFound, records.CodeNotFound, "the record does not exist or you cannot read it")
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	subject := entity.Ref(id)
	if err := removeFollower(ctx, subject, scope.UserID); err != nil {
		return nil, err
	}
	if _, err := records.Accessible(ctx, wanted.RecordType, id, records.Reading); err != nil {
		return &followers.Following{RecordType: subject.Type, RecordID: id, Followers: []followers.Follower{}}, nil
	}
	return following(ctx, subject)
}

func followedRecords(ctx context.Context, kind *string) ([]FollowedRecord, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	only := ""
	if kind != nil {
		only = strings.TrimSpace(*kind)
	}
	if only != "" {
		registry, err := module.Registry(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := registry.Require(only); err != nil {
			return nil, err
		}
	}
	found, err := findFollowed(ctx, scope.UserID, only)
	if err != nil {
		return nil, err
	}
	ids := map[string][]string{}
	for _, one := range found {
		ids[one.record.Type] = append(ids[one.record.Type], one.record.ID)
	}
	labels := map[string]map[string]records.Label{}
	for kind, wanted := range ids {
		if labels[kind], err = records.Labels(ctx, kind, wanted); err != nil {
			return nil, err
		}
	}
	visible := []FollowedRecord{}
	for _, one := range found {
		if label, ok := labels[one.record.Type][one.record.ID]; ok {
			visible = append(visible, FollowedRecord{one.record.Type, one.record.ID, label.Display(), one.origin, clock.Text(one.moment)})
		}
	}
	return visible, nil
}

func ownSettings(ctx context.Context) (*Settings, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	enabled, err := followsOwned(ctx, scope.UserID)
	return &Settings{enabled}, err
}

func changeSettings(ctx context.Context, wanted Settings) (*Settings, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return &wanted, saveSettings(ctx, scope.UserID, wanted.AutoFollowOwned)
}
