package jobs

import (
	"context"
	"testing"
	"time"

	"aphel/access"
)

func TestAJobRunsWithSystemAccess(t *testing.T) {
	worker := &Worker{Timeout: time.Second, Handlers: map[string]Handler{"probe": func(ctx context.Context, _ Reserved) error {
		return access.Require(ctx, access.SystemManage)
	}}}
	if err := worker.invoke(t.Context(), Reserved{Kind: "probe"}); err != nil {
		t.Error(err)
	}
}
