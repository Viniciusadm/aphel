package messaging

import (
	"context"
	"errors"
	"time"

	"aphel/access"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/limit"
	"aphel/mailtext"
)

var tests = limit.Limiter{Scope: "messaging.test", Limit: 20, Window: time.Minute}

type TestResult struct {
	OK        bool    `json:"ok"`
	Detail    *string `json:"detail"`
	ErrorCode *string `json:"error_code"`
	Message   *string `json:"message"`
}

func testChannel(ctx context.Context, id string) (*TestResult, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	if err := tests.Check(ctx, "test", "too many tests, wait a minute"); err != nil {
		return nil, err
	}
	found, err := requireChannel(ctx, id)
	if err != nil {
		return nil, err
	}
	connection, err := found.connection(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := found.provider()
	if err != nil {
		return nil, err
	}
	detail, err := provider.Test(ctx, connection)
	if err == nil {
		return &TestResult{OK: true, Detail: &detail}, recordCheck(ctx, found.id, nil)
	}
	problem := failureOf(err)
	written := mailtext.Truncate(problem.Error(), longestProblem)
	return &TestResult{ErrorCode: &problem.Code, Message: &problem.Message}, recordCheck(ctx, found.id, &written)
}

func failureOf(err error) *messaging.Failure {
	var problem *messaging.Failure
	if errors.As(err, &problem) {
		return problem
	}
	found := fault.From(err)
	return messaging.Failed(found.CodeName(), found.Public())
}
