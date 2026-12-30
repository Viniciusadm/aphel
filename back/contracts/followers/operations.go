package followers

import (
	"aphel/files"
	"aphel/module"
)

type Subject struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type Follower struct {
	User       files.User `json:"user"`
	Origin     string     `json:"origin"`
	FollowedAt string     `json:"followed_at"`
}

type Following struct {
	RecordType string     `json:"record_type"`
	RecordID   string     `json:"record_id"`
	Following  bool       `json:"following"`
	Total      int        `json:"total"`
	Followers  []Follower `json:"followers"`
}

var (
	List     = module.Operation[Subject, *Following]{Key: "followers.list"}
	Follow   = module.Operation[Subject, *Following]{Key: "followers.follow"}
	Unfollow = module.Operation[Subject, *Following]{Key: "followers.unfollow"}
)
