package assistant

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
)

func updateOf(t *testing.T, written string) *update {
	t.Helper()
	var received any
	if err := payload.Decode([]byte(written), &received); err != nil {
		t.Fatal(err)
	}
	return readUpdate(mapIn(received))
}

func TestUpdates(t *testing.T) {
	said := updateOf(t, `{"message":{"chat":{"id":77,"type":"private"},"from":{"first_name":"Ana","last_name":" "},"text":" oi "}}`)
	if said.chat != "77" || *said.chatName != "Ana" || said.text != "oi" || said.audio != nil || said.pressed != nil {
		t.Errorf("%+v", said)
	}
	heard := updateOf(t, `{"message":{"chat":{"id":77,"type":"private"},"caption":"veja","voice":{"file_id":"f","duration":3,"file_size":9,"mime_type":"audio/mpeg"}}}`)
	if *heard.audio != (voice{"f", "audio/ogg", "voice.ogg", 3, 9}) || heard.text != "veja" {
		t.Errorf("%+v", heard.audio)
	}
	song := updateOf(t, `{"message":{"chat":{"id":"77","type":"private"},"audio":{"file_id":"f","mime_type":"audio/mpeg"}}}`)
	if song.audio.name != "voice.mp3" {
		t.Errorf("%+v", song.audio)
	}
	pressed := updateOf(t, `{"callback_query":{"id":5,"data":"x","message":{"message_id":8,"chat":{"id":77,"type":"private"}},"from":{"username":"ana"}}}`)
	if pressed.pressed.id != "5" || *pressed.pressed.message != 8 || *pressed.chatName != "@ana" {
		t.Errorf("%+v", pressed)
	}
	for _, ignored := range []string{`{"message":{"chat":{"id":1,"type":"group"},"text":"a"}}`, `{"edited_message":{}}`, `[]`, `{"callback_query":{"id":1}}`} {
		if found := updateOf(t, ignored); found != nil {
			t.Errorf("%s: %+v", ignored, found)
		}
	}
}

func TestCodes(t *testing.T) {
	code := newCode()
	if found, attempted := startCode("/START@aphel_bot " + strings.ToLower(code)); found != code || !attempted {
		t.Error(found, attempted)
	}
	if found, attempted := startCode("/start abc"); found != "" || !attempted {
		t.Error(found, attempted)
	}
	if found, attempted := startCode("hello " + code); found != "" || attempted {
		t.Error(found, attempted)
	}
	if normalizedCode("ABCD-EF0H") != "" || commandIn("/Novo@bot x") != "/novo" {
		t.Error("wrong code or command")
	}
}

func fieldOf(kind field.Type, options ...string) *knownField {
	definition := &field.Definition{Key: "x", Label: "Campo", Type: kind, Active: true}
	for _, option := range options {
		definition.Options = append(definition.Options, field.Option{Value: strings.ToLower(option), Label: option, Active: true})
	}
	return &knownField{&fields.Resolved{Definition: definition, Access: fields.Editable}, true}
}

func TestCoercion(t *testing.T) {
	people := members{{"0199d6f0-0000-7000-8000-000000000001", "Ana Souza", "ana@example.com"}, {"0199d6f0-0000-7000-8000-000000000002", "Bento Lima", "b@example.com"}, {"3", "Bento Reis", "c@example.com"}}
	for _, sample := range []struct {
		known    *knownField
		value    any
		expected string
		problem  string
	}{
		{fieldOf(field.Number), "R$ 1.234,50", `"1234.50"`, ""}, {fieldOf(field.Number), int64(3), `"3"`, ""}, {fieldOf(field.Number), "1,234.5", `"1234.5"`, ""}, {fieldOf(field.Number), "abc", "", "must be a number"},
		{fieldOf(field.Date), "31/12/2026", `"2026-12-31"`, ""}, {fieldOf(field.Date), "2026-12-31T10:00:00Z", `"2026-12-31"`, ""}, {fieldOf(field.Date), "amanhã", "", "must be a date such as 31/12/2026"},
		{fieldOf(field.Checkbox), "Não", `false`, ""}, {fieldOf(field.Checkbox), nil, `false`, ""}, {fieldOf(field.Checkbox), "talvez", "", "must be yes or no"},
		{fieldOf(field.Select, "Novo", "Fechado"), "FECHADO", `"fechado"`, ""}, {fieldOf(field.Select, "Novo", "Fechado"), "z", "", "must be one of: Novo, Fechado"},
		{fieldOf(field.MultiSelect, "Novo", "Fechado"), "novo; fechado", `["novo","fechado"]`, ""}, {fieldOf(field.User), "ana", `"0199d6f0-0000-7000-8000-000000000001"`, ""},
		{fieldOf(field.User), "bento", "", "more than one member matches bento: Bento Lima, Bento Reis"}, {fieldOf(field.User), "x@example.com", "", "no active member has the email x@example.com"},
		{fieldOf(field.Text), " ", `null`, ""}, {fieldOf(field.File), "x", "", "this kind of field can only be changed in Aphel"},
	} {
		value, err := sample.known.coerce(sample.value, people)
		if sample.problem != "" {
			if err == nil || err.Error() != sample.problem {
				t.Errorf("%v: %v", sample.value, err)
			}
		} else if err != nil || ai.Written(value) != sample.expected {
			t.Errorf("%v: %v %v", sample.value, value, err)
		}
	}
}

func TestShownValues(t *testing.T) {
	known := fieldOf(field.MultiSelect, "Novo", "Fechado")
	if shown := known.shownIn(portuguese, []any{"novo", "outro"}, nil); shown != "Novo, outro" {
		t.Error(shown)
	}
	if shown := fieldOf(field.Checkbox).shownIn(portuguese, true, nil); shown != "Sim" {
		t.Error(shown)
	}
	if shown := fieldOf(field.Text).shownIn(portuguese, nil, nil); shown != "vazio" {
		t.Error(shown)
	}
	hidden := fieldOf(field.Text)
	hidden.Sensitive = true
	set := &fields.Set{Entity: &record.Entity{}, Fields: []fields.Resolved{*hidden.Resolved, *fieldOf(field.Text).Resolved}}
	if found := fieldsKnown(set); len(found.sensitive) != 1 || len(found.shown) != 1 || found.find("CAMPO") == nil {
		t.Errorf("%+v", found)
	}
}

func TestLongRepliesAreSplit(t *testing.T) {
	if parts := split("aaa\nbbb\nccccccccc", 7); !slices.Equal(parts, []string{"aaa\nbbb", "ccccccc", "cc"}) {
		t.Errorf("%q", parts)
	}
	if parts := split(" \n", 7); parts != nil {
		t.Errorf("%q", parts)
	}
}

func TestHistory(t *testing.T) {
	messages := history([]line{{false, "welcome"}, {true, "a"}, {true, "/novo"}, {true, "b"}, {false, "c"}, {false, " "}})
	if len(messages) != 2 || messages[0].Text() != "a\nb" || messages[1].Role != ai.Assistant {
		t.Errorf("%+v", messages)
	}
}

func TestTelegramCalls(t *testing.T) {
	answers := map[string]string{
		"/botT/getMe":   `{"ok":true,"result":{"id":12,"username":"aphel_bot","first_name":"Aphel"}}`,
		"/botT/getFile": `{"ok":true,"result":{"file_path":"voice/a.ogg"}}`, "/file/botT/voice/a.ogg": "sound", "/botT/sendMessage": `{"ok":false,"description":"chat not found"}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/botT/sendMessage" {
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = w.Write([]byte(answers[r.URL.Path]))
	}))
	defer server.Close()
	service := telegram{server.URL, "T"}
	if bot, err := service.me(t.Context()); err != nil || bot.ID != "12" || bot.Username != "aphel_bot" || bot.Name != "Aphel" {
		t.Error(bot, err)
	}
	if content, err := service.download(t.Context(), "f"); err != nil || string(content) != "sound" {
		t.Error(string(content), err)
	}
	if err := service.send(t.Context(), "1", "a"); !fault.Is(err, codeRefused) || fault.From(err).Message != "chat not found" {
		t.Error(err)
	}
	if err := service.setWebhook(t.Context(), "a", "b"); !fault.Is(err, codeUnreachable) {
		t.Error(err)
	}
}
