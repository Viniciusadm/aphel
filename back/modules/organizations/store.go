package organizations

import (
	"context"
	"slices"

	"aphel/clock"
	"aphel/database"
)

const deepestWalk = 64

type member struct {
	id     string
	parent *string
	depth  int
}

func scanMember(row database.Row) (found member, err error) {
	return found, row.Scan(&found.id, &found.parent, &found.depth)
}

func subtree(ctx context.Context, q database.Querier, company string) ([]member, error) {
	found, err := database.All(ctx, q, scanMember, "WITH RECURSIVE subtree (id, parent_company_id, depth) AS ("+
		"SELECT c.id, c.parent_company_id, CAST(0 AS SIGNED) FROM organizations c WHERE c.id = ? AND c.deleted_at IS NULL "+
		"UNION ALL SELECT c.id, c.parent_company_id, s.depth + 1 FROM organizations c JOIN subtree s ON c.parent_company_id = s.id "+
		"WHERE c.deleted_at IS NULL AND s.depth < ?) SELECT id, parent_company_id, depth FROM subtree ORDER BY depth, id", company, deepestWalk)
	seen := map[string]bool{}
	return slices.DeleteFunc(found, func(known member) bool {
		repeated := seen[known.id]
		seen[known.id] = true
		return repeated
	}), err
}

func rootOf(ctx context.Context, q database.Querier, company string) (string, error) {
	lineage, err := database.All(ctx, q, database.Value[string], "WITH RECURSIVE lineage (id, parent_company_id, depth) AS ("+
		"SELECT c.id, c.parent_company_id, CAST(0 AS SIGNED) FROM organizations c WHERE c.id = ? AND c.deleted_at IS NULL "+
		"UNION ALL SELECT c.id, c.parent_company_id, l.depth + 1 FROM organizations c JOIN lineage l ON c.id = l.parent_company_id "+
		"WHERE c.deleted_at IS NULL AND l.depth < ?) SELECT id FROM lineage ORDER BY depth", company, deepestWalk)
	if err != nil || len(lineage) == 0 {
		return company, err
	}
	return lineage[len(lineage)-1], nil
}

func lockedParent(ctx context.Context, tx *database.Tx, company string) (**string, error) {
	return database.First(ctx, tx, database.Value[*string], "SELECT parent_company_id FROM organizations WHERE id = ? AND deleted_at IS NULL FOR UPDATE", company)
}

func lockedLineage(ctx context.Context, tx *database.Tx, company string) ([]string, error) {
	var lineage []string
	for current := &company; current != nil && !slices.Contains(lineage, *current) && len(lineage) <= deepestWalk; {
		parent, err := lockedParent(ctx, tx, *current)
		if err != nil {
			return nil, err
		}
		if parent == nil {
			break
		}
		lineage, current = append(lineage, *current), *parent
	}
	return lineage, nil
}

func lockedHeight(ctx context.Context, tx *database.Tx, company string) (int, error) {
	seen, level, height := []string{company}, []string{company}, 0
	for ; height <= deepestWalk; height++ {
		below, err := database.Select(ctx, tx, database.Value[string],
			database.NewStatement("SELECT id FROM organizations WHERE deleted_at IS NULL AND parent_company_id IN ").AddList(level).Add(" FOR SHARE"))
		if err != nil {
			return 0, err
		}
		if level = slices.DeleteFunc(below, func(id string) bool { return slices.Contains(seen, id) }); len(level) == 0 {
			break
		}
		seen = append(seen, level...)
	}
	return height, nil
}

func childrenOf(ctx context.Context, tx *database.Tx, company string) ([]string, error) {
	return database.All(ctx, tx, database.Value[string], "SELECT id FROM organizations WHERE parent_company_id = ? AND deleted_at IS NULL ORDER BY id FOR UPDATE", company)
}

func detachedChildren(ctx context.Context, tx *database.Tx, company string, parent *string) ([]string, error) {
	return database.All(ctx, tx, database.Value[string], "SELECT id FROM organizations WHERE deleted_at IS NULL AND detached_from_company_id = ? "+
		"AND parent_company_id <=> ? ORDER BY id FOR UPDATE", company, parent)
}

func setParent(ctx context.Context, tx *database.Tx, companies []string, parent *string) error {
	_, err := database.Run(ctx, tx, database.NewStatement("UPDATE organizations SET parent_company_id = ?, updated_at = ? WHERE deleted_at IS NULL AND id IN ", parent, clock.Now()).AddList(companies))
	return err
}

func markDetached(ctx context.Context, tx *database.Tx, companies []string, from string) error {
	_, err := database.Run(ctx, tx, database.NewStatement("UPDATE organizations SET detached_from_company_id = ? WHERE id IN ", from).AddList(companies))
	return err
}

func clearDetached(ctx context.Context, tx *database.Tx, from string) error {
	_, err := database.Exec(ctx, tx, "UPDATE organizations SET detached_from_company_id = NULL WHERE detached_from_company_id = ?", from)
	return err
}
