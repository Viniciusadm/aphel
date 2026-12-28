package database

import "context"

func Exists(ctx context.Context, q Querier, statement string, arguments ...any) (bool, error) {
	found, err := First(ctx, q, Value[bool], "SELECT EXISTS("+statement+")", arguments...)
	return found != nil && *found, err
}

func Pairs(ctx context.Context, q Querier, statement string, arguments ...any) (map[string]string, error) {
	type pair struct{ key, value string }
	found, err := All(ctx, q, func(row Row) (known pair, err error) { return known, row.Scan(&known.key, &known.value) }, statement, arguments...)
	pairs := make(map[string]string, len(found))
	for _, known := range found {
		pairs[known.key] = known.value
	}
	return pairs, err
}
