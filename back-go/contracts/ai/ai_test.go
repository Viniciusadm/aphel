package ai

import (
	"encoding/json"
	"testing"

	"aphel/payload"
)

func TestContentKeepsOnlyTheMembersOfItsKind(t *testing.T) {
	name := "a.pdf"
	for expected, content := range map[string]Content{
		`{"text":"oi","type":"text"}`: {Kind: Text, Text: "oi"},
		`{"data":"b2k=","media_type":"application/pdf","name":"a.pdf","type":"file"}`: FileContent("application/pdf", &name, []byte("oi")),
		`{"content":"x","id":"1","is_error":true,"type":"tool_result"}`:               {Kind: ToolResult, ID: "1", Answer: "x", Failed: true},
	} {
		written, err := json.Marshal(content)
		if err != nil || string(written) != expected {
			t.Errorf("%s, %v", written, err)
		}
		var read Content
		if err := payload.DecodeValues(written, &read, "content"); err != nil {
			t.Error(err)
		}
	}
	message := Message{User, []Content{{Kind: Text, Text: "a"}, {Kind: File}, {Kind: Text, Text: "b"}}}
	if !message.HasFiles() || message.Text() != "ab" {
		t.Error("message text")
	}
}

func TestLabels(t *testing.T) {
	if found := LabelOf(map[string]any{"name": " ", "title": "x"}); found != nil {
		t.Error("the first written label decides", *found)
	}
	if found := LabelOf(map[string]any{"title": "x"}); found == nil || *found != "x" {
		t.Error("title")
	}
}
