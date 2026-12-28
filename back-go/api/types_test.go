package api

import (
	"encoding/json"
	"testing"
)

func TestAbsentAndNullAreDifferent(t *testing.T) {
	var absent, null UpdateTagRequest
	if err := json.Unmarshal([]byte(`{}`), &absent); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"parent_id":null}`), &null); err != nil {
		t.Fatal(err)
	}
	if absent.ParentId.IsSpecified() || !null.ParentId.IsNull() {
		t.Fatal("absent and null fields must not look the same")
	}
}
