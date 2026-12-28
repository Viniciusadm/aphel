package store

import (
	"context"
	"encoding/json"
	"math"

	"aphel/database"
	"aphel/fault"
	"aphel/payload"
)

const codeNotCounter = "plugin_kv_not_a_counter"

type Item struct {
	ID    string
	Value json.RawMessage
}

func scanItem(row database.Row) (found Item, err error) {
	return found, row.Scan(&found.ID, &found.Value)
}

const itemFilter = " WHERE plugin_key = ? AND collection = ? AND item_id = ?"

func Get(ctx context.Context, q database.Querier, plugin, collection, item string) (*Item, error) {
	return database.First(ctx, q, scanItem, "SELECT item_id, value FROM plugins_data"+itemFilter, plugin, collection, item)
}

func Set(ctx context.Context, q database.Querier, plugin, collection, item string, value any) error {
	written, err := database.JSON(value)
	if err == nil {
		_, err = database.Exec(ctx, q, "INSERT INTO plugins_data (plugin_key, collection, item_id, value) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)",
			plugin, collection, item, written)
	}
	return err
}

func SetIfAbsent(ctx context.Context, q database.Querier, plugin, collection, item string, value any) (bool, error) {
	written, err := database.JSON(value)
	if err != nil {
		return false, err
	}
	added, err := database.Exec(ctx, q, "INSERT IGNORE INTO plugins_data (plugin_key, collection, item_id, value) VALUES (?, ?, ?, ?)", plugin, collection, item, written)
	return added == 1, err
}

func Remove(ctx context.Context, q database.Querier, plugin, collection, item string) error {
	_, err := database.Exec(ctx, q, "DELETE FROM plugins_data"+itemFilter, plugin, collection, item)
	return err
}

func Items(ctx context.Context, q database.Querier, plugin, collection string, limit uint32) ([]Item, error) {
	return database.All(ctx, q, scanItem, "SELECT item_id, value FROM plugins_data WHERE plugin_key = ? AND collection = ? ORDER BY item_id LIMIT ?", plugin, collection, limit)
}

func Increment(ctx context.Context, db *database.DB, plugin, collection, item string, delta int64) (next int64, err error) {
	err = db.Transaction(ctx, func(tx *database.Tx) error {
		if _, err := SetIfAbsent(ctx, tx, plugin, collection, item, 0); err != nil {
			return err
		}
		stored, err := database.First(ctx, tx, database.Value[[]byte], "SELECT value FROM plugins_data"+itemFilter+" FOR UPDATE", plugin, collection, item)
		if err != nil {
			return err
		}
		var current json.Number
		if stored == nil || payload.Decode(*stored, &current) != nil {
			return notCounter()
		}
		counted, err := current.Int64()
		if err != nil {
			return notCounter()
		}
		if (delta > 0 && counted > math.MaxInt64-delta) || (delta < 0 && counted < math.MinInt64-delta) {
			return fault.New(fault.Validation, "", "the counter would overflow")
		}
		next = counted + delta
		_, err = database.Exec(ctx, tx, "UPDATE plugins_data SET value = CAST(? AS JSON)"+itemFilter, next, plugin, collection, item)
		return err
	})
	return next, err
}

func notCounter() error {
	return fault.New(fault.Conflict, codeNotCounter, "the stored value is not an integer, so it cannot be incremented")
}
