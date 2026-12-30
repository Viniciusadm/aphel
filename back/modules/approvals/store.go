package approvals

import (
	"context"
	"time"

	"aphel/change"
	"aphel/contracts/approvals"
	"aphel/database"
	"aphel/httpapi"
	"aphel/table"
	"aphel/tenant"
)

var (
	policies = table.New[policy]("approval_policies")
	steps    = table.New[step]("approval_policy_steps")
	requests = table.New[request]("approval_requests")
)

const (
	inOrder     = " ORDER BY position, name, id"
	newestFirst = " ORDER BY requested_at DESC, id DESC"
	oldestFirst = " ORDER BY requested_at, id FOR UPDATE"

	awaiting = " AND status = 'pending' AND EXISTS (SELECT 1 FROM approval_request_approvers a WHERE a.request_id = approval_requests.id " +
		"AND a.step_position = approval_requests.current_step AND a.decision IS NULL AND a.user_id = ?)"
)

func withSteps(ctx context.Context, q database.Querier, found []policy) ([]policy, error) {
	if len(found) == 0 {
		return found, nil
	}
	ids, places := make([]string, len(found)), make(map[string]int, len(found))
	for index := range found {
		ids[index], places[found[index].ID], found[index].Steps = found[index].ID, index, []step{}
	}
	known, err := steps.Where(ctx, q, database.NewStatement("WHERE policy_id IN ").AddList(ids).Add(" ORDER BY position"))
	for _, one := range known {
		owner := &found[places[one.PolicyID]]
		owner.Steps = append(owner.Steps, one)
	}
	return found, err
}

func policiesOf(ctx context.Context, kind string, active *bool) ([]policy, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("WHERE TRUE")
	if kind != "" {
		s.Add(" AND record_type = ?", kind)
	}
	if active != nil {
		s.Add(" AND is_active = ?", *active)
	}
	found, err := policies.Where(ctx, db, s.Add(inOrder))
	if err != nil {
		return nil, err
	}
	return withSteps(ctx, db, found)
}

func findPolicy(ctx context.Context, id string) (*policy, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := policies.Find(ctx, db, id)
	if err != nil || found == nil {
		return nil, err
	}
	complete, err := withSteps(ctx, db, []policy{*found})
	return &complete[0], err
}

func activePolicies(ctx context.Context, tx *database.Tx, kind string, moment approvals.Moment, target *string) ([]policy, error) {
	found, err := policies.Select(ctx, tx, "WHERE is_active = TRUE AND record_type = ? AND moment = ? AND target_id <=> ?"+inOrder, kind, moment, target)
	if err != nil {
		return nil, err
	}
	return withSteps(ctx, tx, found)
}

func configured(ctx context.Context, kind string, moment approvals.Moment) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	installed, err := database.Exists(ctx, db, "SELECT 1 FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'approval_policies'")
	if err != nil || !installed {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM approval_policies WHERE record_type = ? AND moment = ? AND is_active = TRUE LIMIT 1", kind, moment)
}

func place(ctx context.Context, key string) (taken bool, position int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, 0, err
	}
	_, err = database.First(ctx, db, func(row database.Row) (struct{}, error) { return struct{}{}, row.Scan(&taken, &position) },
		"SELECT COALESCE(MAX(`key` = ?), FALSE), COALESCE(MAX(position) + 1, 0) FROM approval_policies", key)
	return taken, position, err
}

func (p *policy) insertSteps(ctx context.Context, tx *database.Tx) error {
	for index := range p.Steps {
		p.Steps[index].PolicyID = p.ID
		if err := steps.Insert(ctx, tx, &p.Steps[index]); err != nil {
			return err
		}
	}
	return nil
}

func (p *policy) insert(ctx context.Context, tx *database.Tx) error {
	if err := policies.Insert(ctx, tx, p); err != nil {
		return err
	}
	return p.insertSteps(ctx, tx)
}

func (p *policy) update(ctx context.Context, tx *database.Tx) error {
	if err := policies.Update(ctx, tx, p); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM approval_policy_steps WHERE policy_id = ?", p.ID); err != nil {
		return err
	}
	return p.insertSteps(ctx, tx)
}

func setPositions(ctx context.Context, tx *database.Tx, ordered []policy, at time.Time) error {
	for index := range ordered {
		if _, err := database.Exec(ctx, tx, "UPDATE approval_policies SET position = ?, updated_at = ? WHERE id = ? AND position <> ?", index, at, ordered[index].ID, index); err != nil {
			return err
		}
	}
	return nil
}

func withApprovers(ctx context.Context, q database.Querier, found []request) ([]request, error) {
	if len(found) == 0 {
		return found, nil
	}
	ids, places := make([]string, len(found)), make(map[string]int, len(found))
	for index := range found {
		ids[index], places[found[index].ID] = found[index].ID, index
	}
	known, err := database.Select(ctx, q, func(row database.Row) (one approver, err error) {
		return one, row.Scan(&one.RequestID, &one.Step, &one.UserID, &one.Decision, &one.Comment, &one.DecidedAt)
	}, database.NewStatement("SELECT request_id, step_position, user_id, decision, comment, decided_at FROM approval_request_approvers WHERE request_id IN ").
		AddList(ids).Add(" ORDER BY step_position, decided_at IS NULL, decided_at, user_id"))
	for _, one := range known {
		owner := &found[places[one.RequestID]]
		owner.Approvers = append(owner.Approvers, one)
	}
	return found, err
}

func completed(ctx context.Context, q database.Querier, found *request, err error) (*request, error) {
	if err != nil || found == nil {
		return nil, err
	}
	complete, err := withApprovers(ctx, q, []request{*found})
	return &complete[0], err
}

func findRequest(ctx context.Context, id string) (*request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := requests.Find(ctx, db, id)
	return completed(ctx, db, found, err)
}

func lockRequest(ctx context.Context, tx *database.Tx, id string) (*request, error) {
	found, err := requests.First(ctx, tx, "WHERE id = ? FOR UPDATE", id)
	return completed(ctx, tx, found, err)
}

func requestsAmong(ctx context.Context, ids []string) ([]request, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := requests.Where(ctx, db, database.NewStatement("WHERE id IN ").AddList(ids).Add(" ORDER BY FIELD(id, "+database.Marks(len(ids))+")", database.Arguments(ids)...))
	if err != nil {
		return nil, err
	}
	return withApprovers(ctx, db, found)
}

func (w *wantedRequests) add(s *database.Statement) *database.Statement {
	if w.subject != nil {
		s.Add(" AND record_type = ? AND record_id = ?", w.subject.Type, w.subject.ID)
	}
	if w.requestedBy != "" {
		s.Add(" AND requested_by = ?", w.requestedBy)
	}
	if w.awaiting != "" {
		s.Add(awaiting, w.awaiting)
	}
	if w.status != "" {
		s.Add(" AND status = ?", w.status)
	}
	if w.moment != "" {
		s.Add(" AND moment = ?", w.moment)
	}
	return s
}

func requestsLike(ctx context.Context, wanted *wantedRequests, page httpapi.Page) ([]request, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], wanted.add(database.NewStatement("SELECT COUNT(*) FROM approval_requests WHERE TRUE")))
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := requests.Where(ctx, db, wanted.add(database.NewStatement("WHERE TRUE")).Add(newestFirst+" LIMIT ? OFFSET ?", page.Size, page.Offset()))
	if err != nil {
		return nil, 0, err
	}
	found, err = withApprovers(ctx, db, found)
	return found, *total, err
}

func pendingCount(ctx context.Context, user string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	count, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM approval_requests WHERE TRUE"+awaiting, user)
	if err != nil {
		return 0, err
	}
	return *count, nil
}

func openRequests(ctx context.Context, tx *database.Tx, checkpoint *approvals.Checkpoint) ([]request, error) {
	return requests.Select(ctx, tx, "WHERE record_type = ? AND record_id = ? AND moment = ? AND target_marker = COALESCE(?, '') "+
		"AND (status = 'pending' OR (status = 'approved' AND consumed_at IS NULL))"+oldestFirst, checkpoint.Record.Type, checkpoint.Record.ID, checkpoint.Moment, checkpoint.TargetID)
}

func pendingFor(ctx context.Context, tx *database.Tx, subject change.Ref) ([]request, error) {
	return requests.Select(ctx, tx, "WHERE record_type = ? AND record_id = ? AND status = 'pending'"+oldestFirst, subject.Type, subject.ID)
}

func pendingOf(ctx context.Context, tx *database.Tx, policyID string) ([]request, error) {
	return requests.Select(ctx, tx, "WHERE policy_id = ? AND status = 'pending'"+oldestFirst, policyID)
}

func requestsFor(ctx context.Context, subject change.Ref) ([]request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return requests.Select(ctx, db, "WHERE record_type = ? AND record_id = ?"+newestFirst, subject.Type, subject.ID)
}

func (r *request) await(ctx context.Context, tx *database.Tx, index int, users []string) error {
	s := database.NewStatement("INSERT IGNORE INTO approval_request_approvers (request_id, step_position, user_id) VALUES ")
	for position, user := range users {
		if position > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?, ?)", r.ID, index, user)
	}
	_, err := database.Run(ctx, tx, s)
	return err
}

func (r *request) recordDecision(ctx context.Context, tx *database.Tx, user string, chosen decision, comment *string, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE approval_request_approvers SET decision = ?, comment = ?, decided_at = ? WHERE request_id = ? AND step_position = ? AND user_id = ? AND decision IS NULL",
		chosen, comment, at, r.ID, r.Step, user)
	return err
}

func consume(ctx context.Context, tx *database.Tx, ids []string, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := database.Run(ctx, tx, database.NewStatement("UPDATE approval_requests SET consumed_at = ?, updated_at = ? WHERE consumed_at IS NULL AND id IN ", at, at).AddList(ids))
	return err
}

func consumeAll(ctx context.Context, tx *database.Tx, subject change.Ref, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE approval_requests SET consumed_at = ?, updated_at = ? WHERE consumed_at IS NULL AND status = 'approved' AND record_type = ? AND record_id = ?", at, at, subject.Type, subject.ID)
	return err
}

func overdue(ctx context.Context, now time.Time) ([]request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := requests.Select(ctx, db, "WHERE status = 'pending' AND due_at IS NOT NULL AND overdue_notified_at IS NULL AND due_at < ? ORDER BY due_at, id LIMIT ?", now, overdueAtOnce)
	if err != nil {
		return nil, err
	}
	return withApprovers(ctx, db, found)
}

func (r *request) markOverdue(ctx context.Context, tx *database.Tx, at time.Time) (bool, error) {
	count, err := database.Exec(ctx, tx, "UPDATE approval_requests SET overdue_notified_at = ? WHERE id = ? AND status = 'pending' AND overdue_notified_at IS NULL", at, r.ID)
	return count == 1, err
}
