package system

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"time"

	"aphel/clock"
	"aphel/fault"
	"aphel/version"
)

const (
	updaterSocket = "APHEL_UPDATER_SOCKET"
	updaterTime   = 20 * time.Second
)

type Release struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	Notes   string `json:"notes"`
}

type Operation struct {
	ID          string  `json:"id"`
	Version     string  `json:"version"`
	Phase       string  `json:"phase"`
	Actor       string  `json:"actor"`
	StartedAt   string  `json:"started_at"`
	FinishedAt  *string `json:"finished_at"`
	BackupID    *string `json:"backup_id"`
	MessageCode *string `json:"message_code"`
}

type UpdateStatus struct {
	Enabled          bool        `json:"enabled"`
	ManagedByConsole bool        `json:"managed_by_console"`
	CurrentVersion   string      `json:"current_version"`
	CheckedAt        *string     `json:"checked_at"`
	Latest           *Release    `json:"latest"`
	Operation        *Operation  `json:"operation"`
	History          []Operation `json:"history"`
}

type ApplyUpdate struct {
	OperationID string `json:"operation_id"`
	Confirm     bool   `json:"confirm"`
}

type updateRequest struct {
	Actor       string  `json:"actor"`
	OperationID *string `json:"operation_id"`
}

func UpdatesInstalled(ctx context.Context) (*UpdateStatus, error) {
	if os.Getenv(updaterSocket) == "" {
		return &UpdateStatus{CurrentVersion: version.Current, History: []Operation{}}, nil
	}
	return askUpdater(ctx, "status", nil)
}

func CheckUpdates(ctx context.Context, actor string) (*UpdateStatus, error) {
	return askUpdater(ctx, "check", &updateRequest{Actor: actor})
}

func PrepareUpdate(ctx context.Context, actor string) (*UpdateStatus, error) {
	return askUpdater(ctx, "prepare", &updateRequest{Actor: actor})
}

func (a ApplyUpdate) Run(ctx context.Context, actor string) (*UpdateStatus, error) {
	if _, valid := clock.ParseID(a.OperationID); !valid || !a.Confirm {
		return nil, fault.New(fault.Validation, "", "confirm the prepared update")
	}
	return askUpdater(ctx, "apply", &updateRequest{actor, &a.OperationID})
}

func noUpdater() error {
	return fault.New(fault.Unavailable, "system_updater_unavailable", "the external update service is not available")
}

func askUpdater(ctx context.Context, action string, asked *updateRequest) (*UpdateStatus, error) {
	socket := os.Getenv(updaterSocket)
	if socket == "" {
		return nil, noUpdater()
	}
	ctx, cancel := context.WithTimeout(ctx, updaterTime)
	defer cancel()
	method, body := http.MethodGet, []byte(nil)
	if asked != nil {
		method = http.MethodPost
		var err error
		if body, err = json.Marshal(asked); err != nil {
			return nil, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://localhost/"+action, bytes.NewReader(body))
	if err != nil {
		return nil, noUpdater()
	}
	request.Header.Set("Content-Type", "application/json")
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, noUpdater()
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusConflict {
		return nil, fault.New(fault.Conflict, "system_update_conflict", "the update state changed; refresh before trying again")
	}
	status := &UpdateStatus{History: []Operation{}}
	if response.StatusCode/100 != 2 || json.NewDecoder(response.Body).Decode(status) != nil {
		return nil, noUpdater()
	}
	status.CurrentVersion = version.Current
	return status, nil
}
