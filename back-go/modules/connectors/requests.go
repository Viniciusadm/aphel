package connectors

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"aphel/clock"
	"aphel/contracts/connectors"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	codeNoRequest    = "connector_request_not_found"
	codeOffline      = "connector_offline"
	codeQueryTimeout = "connector_query_timeout"
	codeQueryFailed  = "connector_query_failed"

	requestPending = "pending"
	requestClaimed = "claimed"
	requestDone    = "done"
	requestFailed  = "failed"
	requestExpired = "expired"

	pollSeconds   = 25
	mostRows      = 10_000
	usualSeconds  = 8
	longestQuery  = time.Minute
	betweenClaims = time.Second
	betweenLooks  = 400 * time.Millisecond
)

func pause(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *connector) next(ctx context.Context, wait uint32) (*request, *connectors.QueryDeclaration, error) {
	deadline := time.Now().Add(time.Duration(min(wait, pollSeconds)) * time.Second)
	for {
		current, err := findConnector(ctx, c.ID)
		if err == nil && current == nil {
			err = notFound()
		}
		if err != nil {
			return nil, nil, err
		}
		claimed, err := current.claim(ctx)
		if err != nil {
			return nil, nil, err
		}
		if claimed != nil {
			declared, err := declaredQuery(ctx, claimed.Source, claimed.Query)
			if err == nil {
				return claimed, declared, nil
			}
			reason := fault.From(err).Error()
			if _, err := answerRequest(ctx, c.ID, claimed.ID, requestFailed, nil, &reason); err != nil {
				return nil, nil, err
			}
			continue
		}
		if !time.Now().Before(deadline) {
			return nil, nil, nil
		}
		if err := pause(ctx, betweenClaims); err != nil {
			return nil, nil, err
		}
	}
}

func (c *connector) claim(ctx context.Context) (claimed *request, err error) {
	if len(c.Sources) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return claimed, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		claimed, err = claimRequest(ctx, tx, c.ID, c.Sources, clock.Now())
		return err
	})
}

func (c *connector) finish(ctx context.Context, written string, rows []map[string]any, problem *string) error {
	missing := fault.New(fault.NotFound, codeNoRequest, "request not found or already answered")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	status, result := requestFailed, (*string)(nil)
	if problem == nil {
		written, err := database.JSON(connectors.QueryResult{Rows: append([]map[string]any{}, rows[:min(len(rows), mostRows)]...)})
		if err != nil {
			return err
		}
		status, result = requestDone, &written
	}
	answered, err := answerRequest(ctx, c.ID, id, status, result, shortened(problem, longestError))
	if err == nil && !answered {
		err = missing
	}
	return err
}

func runQuery(ctx context.Context, wanted connectors.QueryRequest) (*connectors.QueryResult, error) {
	declared, err := declaredQuery(ctx, wanted.Source, wanted.Query)
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(wanted.Params)) {
		if !slices.Contains(declared.Params, key) {
			return nil, fault.Field("invalid query parameters", "params."+key, "is not a parameter of this query")
		}
	}
	asked := &request{ID: clock.NewID(), Source: wanted.Source, Query: wanted.Query, Params: wanted.Params, Status: requestPending}
	if asked.Params == nil {
		asked.Params = map[string]any{}
	}
	if wanted.ConnectorID != nil {
		id, valid := clock.ParseID(*wanted.ConnectorID)
		if !valid {
			return nil, notFound()
		}
		asked.ConnectorID = &id
	}
	known, err := everyConnector(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(known, func(one connector) bool { return asked.reaches(&one) }) {
		return nil, fault.Newf(fault.Unavailable, codeOffline, "no connected agent has the source %s configured; check that the connector is running", wanted.Source)
	}
	asked.RequestedAt = clock.Now()
	if err := insertRequest(ctx, asked); err != nil {
		return nil, err
	}
	seconds := uint32(usualSeconds)
	if wanted.TimeoutSeconds != nil {
		seconds = min(max(*wanted.TimeoutSeconds, 1), uint32(longestQuery/time.Second))
	}
	return asked.wait(ctx, seconds)
}

func (r *request) reaches(one *connector) bool {
	return (r.ConnectorID == nil || *r.ConnectorID == one.ID) && one.online() && slices.Contains(one.Sources, r.Source)
}

func (r *request) wait(ctx context.Context, seconds uint32) (*connectors.QueryResult, error) {
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	for {
		if err := pause(ctx, betweenLooks); err != nil {
			return nil, err
		}
		current, err := answerOf(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		switch {
		case current == nil:
			return nil, fault.New(fault.NotFound, codeNoRequest, "request not found")
		case current.status == requestDone:
			result := &connectors.QueryResult{Rows: []map[string]any{}}
			if len(current.result) > 0 {
				if err := json.Unmarshal(current.result, result); err != nil {
					return nil, fault.Wrap(err, "invalid connector result")
				}
			}
			return result, clearResult(ctx, r.ID)
		case current.status == requestFailed:
			reason := ""
			if current.reason != nil {
				reason = *current.reason
			}
			return nil, fault.New(fault.Unavailable, codeQueryFailed, "the connector could not run the query: "+reason)
		case !time.Now().Before(deadline):
			if err := expireRequest(ctx, r.ID); err != nil {
				return nil, err
			}
			return nil, fault.Newf(fault.Unavailable, codeQueryTimeout, "the connector did not answer within %d seconds", seconds)
		}
	}
}
