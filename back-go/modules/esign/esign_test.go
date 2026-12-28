package esign

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"aphel/change"
	"aphel/contracts/documents"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
)

func answering(answer string, failure error) *provider {
	return &provider{contribution: module.Contribution{Call: func(context.Context, any) (json.RawMessage, error) { return json.RawMessage(answer), failure }}}
}

func fieldsOf(err error) string {
	if err == nil {
		return ""
	}
	var names []string
	for _, one := range fault.From(err).Fields {
		names = append(names, one.Field)
	}
	return strings.Join(names, " ")
}

func TestProvidersAreReadFromTheirContribution(t *testing.T) {
	for data, expected := range map[string]provider{
		`{"label": {"pt-BR": "Prova", "en": "Probe"}, "ordered": true, "max_file_bytes": 2000}`: {Key: "k", Label: "Prova", Ordered: true, MostBytes: 2000},
		`{"label": {"en": "Probe"}, "signers": "provider", "max_file_bytes": 99999999999}`:      {Key: "k", Label: "Probe", SelfSigning: true, MostBytes: mostFileBytes},
		`{"max_file_bytes": 0}`:   {Key: "k", Label: "Title", MostBytes: mostFileBytes},
		`{"max_file_bytes": 1.5}`: {Key: "k", Label: "Title", MostBytes: mostFileBytes},
		`3`:                       {Key: "k", Label: "Title", MostBytes: mostFileBytes},
	} {
		found := providerOf(module.Contribution{Name: "k", Title: "Title", Data: json.RawMessage(data)})
		found.contribution = module.Contribution{}
		if found.Key != expected.Key || found.Label != expected.Label || found.Ordered != expected.Ordered || found.SelfSigning != expected.SelfSigning || found.MostBytes != expected.MostBytes {
			t.Errorf("%s: %+v", data, found)
		}
	}
}

func TestProblemsOfTheProviderAreTranslated(t *testing.T) {
	for answer, code := range map[string]string{
		`{"error": {"code": "unauthorized"}}`: codeUnauthorized, `{"error": {"code": "not_configured", "message": "x"}}`: codeNotConfigured,
		`{"error": {"code": "rejected", "message": "x"}}`: codeRejected, `{"error": "x"}`: codeUnavailable, `{"error": null}`: codeUnavailable,
	} {
		if err := answering(answer, nil).cancel(t.Context(), "e"); !fault.Is(err, code) {
			t.Errorf("%s: %v", answer, err)
		}
	}
	if err := answering("", errors.New("down")).cancel(t.Context(), "e"); !fault.Is(err, codeUnavailable) || !strings.HasSuffix(err.Error(), "down") {
		t.Error(err)
	}
	if err := answering(`{}`, nil).cancel(t.Context(), "e"); err != nil {
		t.Error(err)
	}
}

func TestAnswersOfTheProviderAreChecked(t *testing.T) {
	for answer, valid := range map[string]bool{
		`{"envelope_id": "e", "document_id": "d", "signer_ids": ["1"]}`: true, `{}`: false, `[]`: false,
		`{"envelope_id": "", "document_id": "d", "signer_ids": []}`:                                false,
		`{"envelope_id": "` + strings.Repeat("e", 129) + `", "document_id": "", "signer_ids": []}`: false,
	} {
		sent, err := answering(answer, nil).send(t.Context(), &envelopeRequest{})
		if (err == nil) != valid || valid && (sent.ID != "e" || sent.Completed) {
			t.Errorf("%s: %+v %v", answer, sent, err)
		}
	}
	record := change.Ref{Type: "a.b", ID: "1"}
	if signers, err := answering(`{"signers": [{"name": "Ana"}]}`, nil).plan(t.Context(), record); err != nil || len(signers) != 1 {
		t.Errorf("%v %v", signers, err)
	}
	if _, err := answering(`{"signers": []}`, nil).plan(t.Context(), record); !fault.Is(err, codeRejected) {
		t.Error(err)
	}
	if content, err := answering(`{"content_base64": "b2k="}`, nil).signedDocument(t.Context(), "e", "d"); err != nil || string(content) != "oi" {
		t.Errorf("%q %v", content, err)
	}
	if _, err := answering(`{"content_base64": null}`, nil).signedDocument(t.Context(), "e", "d"); !fault.Is(err, codeNotReady) {
		t.Error(err)
	}
	if _, err := answering(`{"content_base64": "@"}`, nil).signedDocument(t.Context(), "e", "d"); !fault.Is(err, codeUnavailable) {
		t.Error(err)
	}
}

func TestSignersAreCheckedAndTidied(t *testing.T) {
	long, message := strings.Repeat("m", longestMessage+1), " por favor "
	for expected, asked := range map[string]*sending{
		"signers":                 {},
		"signers.0.name":          {writtenRequest: writtenRequest{Signers: []writtenSigner{{Name: " ", Email: "a@b.co"}}}},
		"signers.1.email message": {writtenRequest: writtenRequest{Message: &long, Signers: []writtenSigner{{Name: "a", Email: "a@b.co"}, {Name: "b", Email: " A@B.co "}}}},
		"":                        {writtenRequest: writtenRequest{Message: &message, Signers: []writtenSigner{{Name: " Ana ", Email: " ANA@b.co "}}}},
	} {
		err := asked.check(false)
		if fieldsOf(err) != expected || err != nil && !fault.Is(err, codeInvalid) {
			t.Errorf("%q: %v", expected, err)
		}
		if expected == "" && (asked.Signers[0].Name != "Ana" || asked.Signers[0].Email != "ana@b.co" || *asked.Message != "por favor") {
			t.Errorf("%+v", asked)
		}
	}
	alone := &sending{writtenRequest: writtenRequest{Signers: []writtenSigner{{}}}}
	if err := alone.check(true); err != nil || len(alone.Signers) != 0 {
		t.Errorf("%v %+v", err, alone.Signers)
	}
}

func TestEmailAddresses(t *testing.T) {
	for email, valid := range map[string]bool{"a@b.co": true, "a": false, "@b.co": false, "a@b": false, "a@.co": false, "a@b.": false, "a@b@c.co": false, "a b@c.co": false, strings.Repeat("e", 250) + "@b.co": false} {
		if validEmail(email) != valid {
			t.Error(email)
		}
	}
}

func TestFilesMustBeSmallPDFs(t *testing.T) {
	by := &provider{Label: "Prova", MostBytes: 2 << 20}
	for code, file := range map[string]*files.File{
		codeNotPDF: {Type: "text/plain", Size: 1}, codeTooLarge: {Type: typePDF, Size: 3 << 20}, codeUnreadableFile: {Type: typePDF, Size: mostReadBytes + 1},
	} {
		if err := by.checkFile(file); !fault.Is(err, code) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if err := by.checkFile(&files.File{Type: typePDF, Size: 2 << 20}); err != nil {
		t.Error(err)
	}
}

func TestOnlyAcceptedRequestsAreOpen(t *testing.T) {
	open := []string{statusSent, statusCancelPending, statusCancelling, statusUnknown}
	for _, status := range []string{statusQueued, statusSending, statusSent, statusCancelPending, statusCancelling, statusUnknown, statusFailed, statusCompleted, statusRefused, statusCancelled, statusExpired} {
		if (&request{Status: status}).open() != slices.Contains(open, status) {
			t.Error(status)
		}
	}
}

func TestNoticesThatChangeNothing(t *testing.T) {
	signed := []signer{{Email: "ana@b.co", Status: signerSigned}}
	email := "ana@b.co"
	for name, known := range map[string]struct {
		request request
		notice  noticeInput
	}{
		"signed twice":      {request{Status: statusSent, Signers: signed}, noticeInput{Kind: new(documents.SignerSigned), SignerEmail: &email}},
		"nobody named":      {request{Status: statusSent, Signers: signed}, noticeInput{Kind: new(documents.SignerRefused)}},
		"completed twice":   {request{Status: statusCompleted}, noticeInput{Kind: new(documents.Completed)}},
		"expired when done": {request{Status: statusCompleted}, noticeInput{Kind: new(documents.Expired)}},
		"cancelled twice":   {request{Status: statusCancelled}, noticeInput{Kind: new(documents.Cancelled)}},
	} {
		if event, _, err := known.request.follow(t.Context(), nil, &known.notice); event != "" || err != nil {
			t.Errorf("%s: %s %v", name, event, err)
		}
	}
}

func TestNoticesAreTidied(t *testing.T) {
	input := noticeInput{EventID: " 1 ", Event: strings.Repeat("e", 70), References: append([]string{" a ", "", strings.Repeat("r", 129)}, slices.Repeat([]string{"b"}, 30)...)}
	if err := input.tidy(); err != nil || input.EventID != "1" || len(input.Event) != longestEvent || len(input.References) != mostReferences || input.References[0] != "a" {
		t.Fatalf("%v %+v", err, input)
	}
	for _, id := range []string{" ", strings.Repeat("e", 201)} {
		if err := (&noticeInput{EventID: id}).tidy(); !fault.Is(err, codeInvalid) {
			t.Error(err)
		}
	}
}

func TestLettersAreCheckedAndWritten(t *testing.T) {
	letter := writtenLetter{Recipients: []string{" B@x.co ", "a@x.co", "b@x.co", " "}}
	if err := letter.check(); err != nil || !slices.Equal(letter.Recipients, []string{"a@x.co", "b@x.co"}) {
		t.Fatalf("%v %v", err, letter.Recipients)
	}
	if err := (&writtenLetter{Recipients: []string{"x"}}).check(); fieldsOf(err) != "recipients" {
		t.Error(err)
	}
	if usual := letter.compose("a.pdf", "en-US"); usual.Subject != "Signed document: a.pdf" || usual.Text != "The signed document is attached." {
		t.Errorf("%+v", usual)
	}
	message := "Olá <b>\nsegue"
	letter.Message = &message
	if own := letter.compose("a.pdf", "pt-BR"); own.Subject != "Documento assinado: a.pdf" || own.Text != message || own.HTML != "<p>Olá &lt;b&gt;<br>segue</p>" {
		t.Errorf("%+v", own)
	}
}

func TestTheSignedFileKeepsTheName(t *testing.T) {
	for name, expected := range map[string]string{"a.pdf": "a (assinado).pdf", "A.PDF": "A (assinado).pdf", "a": "a (assinado).pdf", "a.pdf.pdf": "a.pdf (assinado).pdf"} {
		if found := (&request{FileName: name}).signedName(); found != expected {
			t.Errorf("%s: %s", name, found)
		}
	}
}
