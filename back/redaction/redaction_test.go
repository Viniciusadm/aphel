package redaction

import "testing"

func TestTextsAreRedactedAsWholeWords(t *testing.T) {
	wanted := New()
	wanted.AddFullName("Ana Lima")
	wanted.AddMentions([]any{"(11) 98888-7777", "ana@example.com"})
	mentions := wanted.Mentions()
	for written, expected := range map[string]string{
		"Fale com ANA LIMA hoje":                  "Fale com [redacted] hoje",
		"Mariana Lima ligou":                      "Mariana Lima ligou",
		"ana@example.com, ana@example.com.br":     "[redacted], [redacted].br",
		`{"field":"x","old":"ana lima","n":1.50}`: `{"field":"x","n":1.50,"old":"[redacted]"}`,
		"liga 11988887777":                        "liga [redacted]",
	} {
		if redacted, _ := mentions.ApplyText(written); redacted != expected {
			t.Errorf("%q: %q", written, redacted)
		}
	}
}

func TestNamedFieldsAreRedactedWhole(t *testing.T) {
	wanted := New()
	wanted.AddField("email")
	redacted, changed := wanted.ApplyText(`[{"field":"email","new":"b","old":null},{"email":"x","name":"y"}]`)
	if !changed || redacted != `[{"field":"email","new":"[redacted]","old":null},{"email":"[redacted]","name":"y"}]` {
		t.Error(redacted, changed)
	}
	if _, again := wanted.ApplyText(redacted); again {
		t.Error("redacting twice reported a change")
	}
}

func TestSubjectLabelsAndHash(t *testing.T) {
	for expected, subject := range map[string]Subject{
		"a***@e***.com": {Kind: Email, Email: "ana@example.com"},
		"***7777":       {Kind: Phone, Phone: "+5511988887777", Digits: "11988887777"},
		"A*** L***":     {Kind: Text, Text: "Ana Lima"},
	} {
		if label := subject.Label(); label != expected {
			t.Error(label, expected)
		}
	}
	phone := Subject{Kind: Phone, Phone: "+5511988887777", Digits: "11988887777"}
	if numbers := phone.PhoneDigits(); len(numbers) != 2 || numbers[1] != "5511988887777" || len(phone.Hash()) != 64 {
		t.Error(numbers)
	}
}
