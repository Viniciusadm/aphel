package org_export

import (
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
)

const (
	exportType = "org_export.organization_export"
	permission = "organization.export"
	runKind    = "organization_export.run"

	eventRequested = "organization_export.requested"
	eventDeleted   = "organization_export.deleted"
	eventCompleted = "organization_export.completed"
	eventFailed    = "organization_export.failed"
	eventRestored  = "organization.restored"

	codeNotFound   = "organization_export_not_found"
	codeInProgress = "organization_export_in_progress"
	codeNotReady   = "organization_export_not_ready"
	codeInvalid    = "invalid_organization_export"
	codeNotEmpty   = "organization_not_empty"

	genericFailure = "the organization export could not be completed"
	longestReason  = 500

	queued    = "queued"
	running   = "running"
	completed = "completed"
	failed    = "failed"

	format        = "aphel.organization_export"
	formatVersion = 1
	archiveType   = "application/zip"

	manifestFile = "manifest.json"
	packageFile  = "config/package.json"
	keysFile     = "config/keys.json"
	membersFile  = "members.jsonl"
	filesFile    = "files/files.jsonl"
	blobsFolder  = "files/blobs/"
)

type summary struct {
	Records      map[string]uint64 `json:"records"`
	Datasets     map[string]uint64 `json:"datasets"`
	Members      uint64            `json:"members"`
	Files        uint64            `json:"files"`
	FileBytes    uint64            `json:"file_bytes"`
	MissingFiles uint64            `json:"missing_files"`
	ArchiveBytes uint64            `json:"archive_bytes"`
}

type stored struct {
	ID            string        `db:"id,key"`
	Status        string        `db:"status"`
	IncludeFiles  bool          `db:"include_files,fixed"`
	FileID        *string       `db:"file_id"`
	Summary       *summary      `db:"summary"`
	FailureReason *string       `db:"failure_reason"`
	RequestedBy   string        `db:"requested_by,fixed"`
	CreatedAt     clock.Moment  `db:"created_at,fixed"`
	UpdatedAt     clock.Moment  `db:"updated_at"`
	StartedAt     *clock.Moment `db:"started_at"`
	FinishedAt    *clock.Moment `db:"finished_at"`
}

type requester struct {
	ID   string  `json:"id"`
	Name *string `json:"display_name"`
}

type view struct {
	ID            string        `json:"id"`
	Status        string        `json:"status"`
	IncludeFiles  bool          `json:"include_files"`
	Summary       *summary      `json:"summary"`
	FailureReason *string       `json:"failure_reason"`
	RequestedBy   requester     `json:"requested_by"`
	CreatedAt     clock.Moment  `json:"created_at"`
	UpdatedAt     clock.Moment  `json:"updated_at"`
	StartedAt     *clock.Moment `json:"started_at"`
	FinishedAt    *clock.Moment `json:"finished_at"`
}

type profile struct {
	Name     string `json:"name"`
	Locale   string `json:"locale"`
	Timezone string `json:"timezone"`
	Currency string `json:"currency"`
}

type manifest struct {
	Format        string   `json:"format"`
	FormatVersion uint32   `json:"format_version"`
	AphelVersion  string   `json:"aphel_version"`
	ExportedAt    string   `json:"exported_at"`
	ExportID      string   `json:"export_id"`
	Organization  profile  `json:"organization"`
	IncludeFiles  bool     `json:"include_files"`
	Counts        summary  `json:"counts"`
	Modules       []string `json:"modules,omitempty"`
	Entries       []entry  `json:"entries"`
}

type member struct {
	ID       string   `json:"id"`
	Email    string   `json:"email"`
	Name     string   `json:"display_name"`
	Role     string   `json:"role"`
	Roles    []string `json:"additional_roles,omitempty"`
	Status   string   `json:"status"`
	Password *string  `json:"password_hash,omitempty"`
	Locale   *string  `json:"locale,omitempty"`
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "organization export was not found")
}

func (s *stored) finished() bool { return s.Status == completed || s.Status == failed }

func (s *stored) ref() *change.Ref { return &change.Ref{Type: exportType, ID: s.ID} }

func (s *stored) shown(name *string) *view {
	return &view{
		ID: s.ID, Status: s.Status, IncludeFiles: s.IncludeFiles, Summary: s.Summary, FailureReason: s.FailureReason,
		RequestedBy: requester{s.RequestedBy, name}, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, StartedAt: s.StartedAt, FinishedAt: s.FinishedAt,
	}
}
