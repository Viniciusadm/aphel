package publication

import (
	"slices"
	"strings"
	"testing"

	"aphel/contracts/publication"
	"aphel/fault"
	"aphel/record"
	"aphel/schema"
)

func declaredEntity(t *testing.T, fields string) *record.Entity {
	t.Helper()
	declared, err := schema.Read([]byte(`{"storage":"managed","fields":[` + fields + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	entity, err := declared.Entity("probe.page", "probe.page.read")
	if err != nil {
		t.Fatal(err)
	}
	return entity
}

func TestDefinitionPairsDraftsWithPublishedFields(t *testing.T) {
	entity := declaredEntity(t, `{"key":"title","label":"T","type":"text","published_by":"publication"},{"key":"photo","label":"P","type":"file","published_by":"publication"}`)
	found, err := resolve(entity, publication.Declaration{Entity: entity.Type, Permission: "probe.publish"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(found.fields, []mapping{{"draft_title", "title", false}, {"draft_photo", "photo", true}}) || found.format != 1 {
		t.Error(found.fields, found.format)
	}
	draft, err := found.draftIn(record.Values{"draft_title": "Oi", "draft_photo": "0190A1B2-0000-7000-8000-000000000001", "updated_at": "2026-01-02T03:04:05.000001Z"})
	if err != nil || !slices.Equal(draft.files, []string{"0190a1b2-0000-7000-8000-000000000001"}) || draft.version == nil {
		t.Error(draft, err)
	}
	if _, err := found.draftIn(record.Values{"draft_title": strings.Repeat("a", largestPayload)}); !fault.Is(err, codePayloadTooLarge) {
		t.Error(err)
	}
}

func TestEntitiesWithoutPublishedFieldsAreRefused(t *testing.T) {
	entity := declaredEntity(t, `{"key":"title","label":"T","type":"text"}`)
	if _, err := resolve(entity, publication.Declaration{Entity: entity.Type}); !fault.Is(err, codeDefinition) {
		t.Error(err)
	}
}

func TestFilesAreFoundInsideWrittenDocuments(t *testing.T) {
	id := "0190a1b2-0000-7000-8000-000000000001"
	for _, value := range []any{id, `{"image":{"src":"` + id + `"}}`, []any{"x", map[string]any{"a": id}}} {
		if found := fileIDs(value, nil); !slices.Equal(found, []string{id}) {
			t.Error(value, found)
		}
	}
	if found := fileIDs(`"`+id+`"`, nil); found != nil {
		t.Error(found)
	}
}

func TestReasonsOfRefusedPublications(t *testing.T) {
	if reasonOf(fault.New(fault.Forbidden, "", "x")) != "permission_denied" || reasonOf(notPublishable("x")) != codeNotPublishable {
		t.Error("reasons")
	}
	if !transient(fault.New(fault.Unavailable, "", "")) || transient(recordNotFound()) {
		t.Error("only temporary failures are tried again")
	}
}

func TestStatusIDs(t *testing.T) {
	id := "0190a1b2-0000-7000-8000-000000000001"
	if found, err := requestedIDs(id + ", ," + id); err != nil || len(found) != 1 {
		t.Error(found, err)
	}
	if _, err := requestedIDs("x"); err == nil {
		t.Error("invalid ids are refused")
	}
}
