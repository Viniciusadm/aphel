package isolation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	"aphel/clock"
	"aphel/tenancy"
)

const (
	sessionCookie = "aphel_session="
	whoAmI        = "/api/v1/auth/me"
	teams         = "/api/v1/teams"
)

func (c *check) send(ctx context.Context, method, host, path, cookie string, body any) (*httptest.ResponseRecorder, error) {
	written, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	request := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(string(written)))
	request.Host, request.RemoteAddr = host, "127.0.0.1:0"
	request.Header.Set("X-Requested-With", "aphel")
	request.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	answer := httptest.NewRecorder()
	c.handler.ServeHTTP(answer, request)
	return answer, nil
}

func (c *check) signIn(ctx context.Context, one *side) error {
	answer, err := c.send(ctx, http.MethodPost, one.host, "/api/v1/auth/login", "", map[string]string{"email": one.email, "password": one.password})
	if err != nil {
		return err
	}
	for _, written := range answer.Header().Values("Set-Cookie") {
		if strings.HasPrefix(written, sessionCookie) {
			one.cookie, _, _ = strings.Cut(written, ";")
			return nil
		}
	}
	_, err = broken("signing in to %s answered %d without a session", one.tenant.Slug, answer.Code)
	return err
}

func (c *check) sessions(ctx context.Context) (string, error) {
	if err := c.signIn(ctx, c.first); err != nil {
		return "", err
	}
	if err := c.signIn(ctx, c.second); err != nil {
		return "", err
	}
	own, err := c.send(ctx, http.MethodGet, c.first.host, whoAmI, c.first.cookie, nil)
	if err != nil {
		return "", err
	}
	if own.Code != http.StatusOK {
		return broken("A's session on A answered %d", own.Code)
	}
	foreign, err := c.send(ctx, http.MethodGet, c.second.host, whoAmI, c.first.cookie, nil)
	if err != nil {
		return "", err
	}
	if foreign.Code != http.StatusUnauthorized {
		return broken("A's session on B answered %d", foreign.Code)
	}
	return "a session of A is refused on B", nil
}

func (c *check) records(ctx context.Context) (string, error) {
	created, err := c.send(ctx, http.MethodPost, c.first.host, teams, c.first.cookie, map[string]string{"name": c.marker})
	if err != nil {
		return "", err
	}
	if created.Code >= http.StatusMultipleChoices {
		return broken("creating a team on A answered %d", created.Code)
	}
	var team struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &team); err != nil || team.Data.ID == "" {
		return broken("creating a team on A answered without an id")
	}
	own, err := c.send(ctx, http.MethodGet, c.first.host, teams, c.first.cookie, nil)
	if err != nil {
		return "", err
	}
	if !strings.Contains(own.Body.String(), c.marker) {
		return broken("A does not list its own team")
	}
	foreign, err := c.send(ctx, http.MethodGet, c.second.host, teams, c.second.cookie, nil)
	switch {
	case err != nil:
		return "", err
	case foreign.Code != http.StatusOK:
		return broken("listing teams on B answered %d", foreign.Code)
	case strings.Contains(foreign.Body.String(), c.marker):
		return broken("B lists the team created on A")
	}
	c.teamID = team.Data.ID
	return "a team created on A is listed on A only", nil
}

func (c *check) unknownHosts(ctx context.Context) (string, error) {
	answer, err := c.send(ctx, http.MethodGet, "missing-"+clock.NewID()+"."+domain, whoAmI, "", nil)
	if err != nil {
		return "", err
	}
	if answer.Code != http.StatusNotFound {
		return broken("an unknown host answered %d", answer.Code)
	}
	return "an unknown host answers 404", nil
}

func (c *check) suspension(ctx context.Context) (string, error) {
	slug, directory := c.second.tenant.Slug, c.dispatcher.Directory
	if err := c.control.Suspend(ctx, tenancy.Actor{}, slug); err != nil {
		return "", err
	}
	if err := directory.Refresh(ctx); err != nil {
		return "", err
	}
	c.dispatcher.Runtimes.Retain(directory)
	answer, err := c.send(ctx, http.MethodGet, c.second.host, whoAmI, c.second.cookie, nil)
	if err != nil {
		return "", err
	}
	if err := c.control.Resume(ctx, tenancy.Actor{}, slug); err != nil {
		return "", err
	}
	if answer.Code != http.StatusServiceUnavailable {
		return broken("a suspended tenant answered %d", answer.Code)
	}
	return "a suspended tenant answers 503 even with a valid session", nil
}
