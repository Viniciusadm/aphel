package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"slices"
	"strings"

	"aphel/contracts/ai"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
)

const (
	ReindexJob    = "ai.reindex_vectors"
	embeddedBatch = 64
	longestKey    = 100
	mostMatches   = 50
)

type Vectors struct{ Gateway *Gateway }

type vector struct {
	item  string
	hash  string
	text  string
	value []float32
}

type storedVector struct{ Item, Model, Hash string }

type storedMatch struct {
	Group, Item string
	Value       []byte
}

func checkKey(name, value string) error {
	if strings.TrimSpace(value) == "" || len([]rune(value)) > longestKey {
		return fault.New(fault.Validation, "ai_invalid_vector_item", name+" must have between 1 and 100 characters")
	}
	return nil
}

func normalize(value []float32) []float32 {
	var sum float32
	for _, part := range value {
		sum += part * part
	}
	if length := float32(math.Sqrt(float64(sum))); length > 0 {
		for index := range value {
			value[index] /= length
		}
	}
	return value
}

func packed(value []float32) []byte {
	written := make([]byte, 0, 4*len(value))
	for _, part := range value {
		written = binary.LittleEndian.AppendUint32(written, math.Float32bits(part))
	}
	return written
}

func similarity(value []float32, stored []byte) float32 {
	if len(stored)/4 != len(value) {
		return -math.MaxFloat32
	}
	var sum float32
	for index, part := range value {
		sum += part * math.Float32frombits(binary.LittleEndian.Uint32(stored[4*index:]))
	}
	return sum
}

func (v *Vectors) embed(ctx context.Context, task string, items []*vector) (model string, err error) {
	for batch := range slices.Chunk(items, embeddedBatch) {
		texts := make([]string, len(batch))
		for index, item := range batch {
			texts[index] = item.text
		}
		answered, err := v.Gateway.Embed(ctx, ai.Options{Task: task}, texts)
		if err != nil {
			return "", err
		}
		if len(answered.Vectors) != len(batch) {
			return "", unavailable(CodeInvalid, "the embedding model returned a different number of vectors")
		}
		model = answered.Model
		for index, item := range batch {
			item.value = normalize(answered.Vectors[index])
		}
	}
	return model, nil
}

func itemsOf(group *ai.VectorGroup) ([]*vector, error) {
	seen := map[string]bool{}
	var items []*vector
	for _, given := range group.Items {
		if strings.TrimSpace(given.Text) == "" || seen[given.ID] {
			continue
		}
		seen[given.ID] = true
		if err := checkKey("item_id", given.ID); err != nil {
			return nil, err
		}
		sum := sha256.Sum256([]byte(given.Text))
		items = append(items, &vector{item: given.ID, text: given.Text, hash: hex.EncodeToString(sum[:])})
	}
	return items, nil
}

func (v *Vectors) replace(ctx context.Context, task, collection string, group *ai.VectorGroup, force bool) error {
	if err := checkKey("collection", collection); err != nil {
		return err
	}
	if err := checkKey("group", group.Group); err != nil {
		return err
	}
	items, err := itemsOf(group)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return v.Remove(ctx, collection, group.Group)
	}
	stored, err := vectorsOf(ctx, collection, group.Group)
	if err != nil {
		return err
	}
	var pending, unchanged []*vector
	for _, item := range items {
		if known, found := stored[item.item]; found && known.Hash == item.hash && !force {
			unchanged = append(unchanged, item)
		} else {
			pending = append(pending, item)
		}
	}
	model := ""
	if len(pending) > 0 {
		if model, err = v.embed(ctx, task, pending); err != nil {
			return err
		}
		stale := slices.DeleteFunc(unchanged, func(item *vector) bool { return stored[item.item].Model == model })
		if len(stale) > 0 {
			if _, err := v.embed(ctx, task, stale); err != nil {
				return err
			}
			pending = append(pending, stale...)
		}
	}
	return saveVectors(ctx, collection, group.Group, model, items, pending)
}

func (v *Vectors) Replace(ctx context.Context, task, collection string, group ai.VectorGroup) error {
	return v.replace(ctx, task, collection, &group, false)
}

func (v *Vectors) Remove(ctx context.Context, collection, group string) error {
	return removeVectors(ctx, collection, group)
}

func (v *Vectors) Nearest(ctx context.Context, query ai.VectorQuery) ([]ai.VectorMatch, error) {
	if strings.TrimSpace(query.Text) == "" || query.Limit <= 0 {
		return nil, nil
	}
	asked := &vector{text: query.Text}
	model, err := v.embed(ctx, query.Task, []*vector{asked})
	if err != nil || query.Narrowed && len(query.Groups) == 0 {
		return nil, err
	}
	stored, err := vectorsIn(ctx, &query, model)
	if err != nil {
		return nil, err
	}
	var matches []ai.VectorMatch
	for _, known := range stored {
		if score := similarity(asked.value, known.Value); score > 0 {
			matches = append(matches, ai.VectorMatch{Group: known.Group, ID: known.Item, Score: score})
		}
	}
	slices.SortStableFunc(matches, func(left, right ai.VectorMatch) int {
		switch {
		case left.Score > right.Score:
			return -1
		case left.Score < right.Score:
			return 1
		}
		return 0
	})
	return matches[:min(len(matches), query.Limit, mostMatches)], nil
}

func (v *Vectors) Reindex(ctx context.Context, _ jobs.Reserved) error {
	sources, err := module.Extensions[*ai.VectorSource](ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		routed, err := v.Gateway.Routed(ctx, source.Task)
		if err != nil {
			return err
		}
		if !routed {
			continue
		}
		groups, err := source.Groups(ctx)
		if err != nil {
			return err
		}
		for index := range groups {
			if err := v.replace(ctx, source.Task, source.Collection, &groups[index], true); err != nil {
				return err
			}
		}
	}
	return nil
}

func vectorsOf(ctx context.Context, collection, group string) (map[string]storedVector, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := storedItems(ctx, db, collection, group)
	found := make(map[string]storedVector, len(rows))
	for _, row := range rows {
		found[row.Item] = row
	}
	return found, err
}

func saveVectors(ctx context.Context, collection, group, model string, kept, written []*vector) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := forgetOthers(ctx, tx, collection, group, kept); err != nil {
			return err
		}
		for _, item := range written {
			if err := saveVector(ctx, tx, collection, group, model, item); err != nil {
				return err
			}
		}
		return nil
	})
}
