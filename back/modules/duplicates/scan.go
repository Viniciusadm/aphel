package duplicates

import (
	"context"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/jobs"
)

type scanned struct{ records, candidates int }

func scan(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	if err := markRunning(ctx); err != nil {
		return err
	}
	known, err := kinds(ctx)
	if err != nil {
		return err
	}
	var done scanned
	for _, one := range known {
		found, err := one.scanAll(ctx)
		if err != nil {
			if failure := markFinished(ctx, "failed", done); failure != nil {
				return failure
			}
			return err
		}
		done.records += found.records
		done.candidates += found.candidates
	}
	if err := markFinished(ctx, "completed", done); err != nil {
		return err
	}
	slog.InfoContext(ctx, "duplicate scan finished", "records", done.records, "candidates", done.candidates)
	return nil
}

func (k *kind) scanAll(ctx context.Context) (done scanned, err error) {
	enabled, err := k.enabled(ctx)
	if err != nil || len(enabled) == 0 {
		return done, err
	}
	if done.records, err = k.count(ctx); err != nil {
		return done, err
	}
	paired := map[pair]bool{}
	for _, one := range k.passes(enabled) {
		if err := k.scanPass(ctx, &one, enabled, paired); err != nil {
			return done, err
		}
	}
	done.candidates = len(paired)
	return done, nil
}

func (k *kind) scanPass(ctx context.Context, one *pass, enabled []rule, paired map[pair]bool) error {
	near := &window{kind: k, rules: enabled, pass: one}
	var waiting []match
	var after *keyed
	for {
		page, err := k.page(ctx, one, after)
		if err != nil {
			return err
		}
		for index := range page {
			after = &page[index]
			for _, found := range near.push(after.key, after.fingerprint) {
				if !paired[found.pair] {
					paired[found.pair] = true
					waiting = append(waiting, found)
				}
			}
			if len(waiting) >= flushSize {
				if err := k.keep(ctx, waiting); err != nil {
					return err
				}
				waiting = nil
			}
		}
		if len(page) < scanBatch {
			return k.keep(ctx, waiting)
		}
	}
}

func cleanup(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	known, err := kinds(ctx)
	if err != nil {
		return err
	}
	for _, one := range known {
		if err := one.cleanup(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (k *kind) cleanup(ctx context.Context) error {
	enabled, err := k.enabled(ctx)
	if err != nil || len(enabled) == 0 {
		return err
	}
	for after := ""; ; {
		page, err := k.waiting(ctx, after)
		if err != nil || len(page) == 0 {
			return err
		}
		after = page[len(page)-1].id
		var ids []string
		for _, one := range page {
			ids = append(ids, one.record, one.duplicate)
		}
		slices.Sort(ids)
		current, err := k.fingerprints(ctx, slices.Compact(ids))
		if err != nil {
			return err
		}
		known := make(map[string]*fingerprint, len(current))
		for _, one := range current {
			known[one.id] = one
		}
		stale, changed := k.review(page, known, enabled)
		if err := settle(ctx, stale, changed); err != nil || len(page) < cleanupBatch {
			return err
		}
	}
}

func (k *kind) review(page []waiting, known map[string]*fingerprint, enabled []rule) (stale []string, changed []waiting) {
	for _, one := range page {
		left, right := known[one.record], known[one.duplicate]
		var matched []rule
		if left != nil && right != nil {
			matched = k.matched(left, right, enabled)
		}
		if len(matched) == 0 {
			stale = append(stale, one.id)
		} else if !slices.Equal(matched, one.rules) {
			one.rules = matched
			changed = append(changed, one)
		}
	}
	return stale, changed
}
