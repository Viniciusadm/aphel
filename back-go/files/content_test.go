package files

import (
	"strings"
	"testing"
	"time"
)

func TestDetectFindsTheTypeInTheContent(t *testing.T) {
	compoundDocument := func(class string) string {
		content := make([]byte, 2048)
		copy(content, compoundMagic)
		content[sectorShiftAt] = 9
		content[firstDirectoryAt] = 1
		copy(content[1024+classAt:], class)
		return string(content)
	}
	for name, sample := range map[string]struct{ file, content, kind string }{
		"png":               {"a.txt", "\x89PNG\r\n", "image/png"},
		"pdf after spaces":  {"a", "\n\n%PDF-1.4", "application/pdf"},
		"old document":      {"a", compoundDocument(wordClass), "application/msword"},
		"old sheet":         {"a", compoundDocument(excelClass), "application/vnd.ms-excel"},
		"unknown compound":  {"a", compoundDocument("nothing"), refused},
		"cut compound":      {"a", compoundMagic + strings.Repeat("\xff", 60), refused},
		"open document":     {"a", zipped + strings.Repeat("\x00", 26) + "mimetypeapplication/vnd.oasis.opendocument.text", "application/vnd.oasis.opendocument.text"},
		"broken office":     {"a", zipped + "\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\xff\xff\xff\xff\x00\x00\x00\x00\x00\x00\x00\x00[Content_Types].xml", "application/zip"},
		"comma separated":   {"A.CSV", "a;b", typeCSV},
		"accented text":     {"a.bin", "ação", typeText},
		"markup after mark": {"a.txt", "\uFEFF \n<script>", refused},
		"binary":            {"a.txt", "a\x00b", refused},
		"program":           {"a.txt", "MZ\x90", refused},
		"huge box size":     {"a", "\xff\xff\xff\xffftypmif1\x00\x00\x00\x00heic", refused},
	} {
		t.Run(name, func(t *testing.T) {
			if kind := detect([]byte(sample.content), sample.file); kind != sample.kind {
				t.Errorf("detected %q instead of %q", kind, sample.kind)
			}
		})
	}
}

func TestDataXMLAcceptsOnlyPlainDocuments(t *testing.T) {
	for content, accepted := range map[string]bool{
		`<?xml version="1.0" encoding="ISO-8859-1"?><nfe><a>1</a></nfe>`: true,
		"\uFEFF<a/>":       true,
		`<a>`:              false,
		`<a/><b/>`:         false,
		`<!DOCTYPE a><a/>`: false,
		`<a><script/></a>`: false,
		`<a xmlns:x="http://www.w3.org/2000/svg"><x:g/></a>`: false,
		`<?xml-stylesheet href="x"?><a/>`:                    false,
		``:                                                   false,
	} {
		if dataXML([]byte(content), "nota.xml") != accepted {
			t.Errorf("%q: accepted should be %v", content, accepted)
		}
	}
	if dataXML([]byte("<a/>"), "nota.txt") {
		t.Error("only the xml extension is accepted")
	}
}

func TestNames(t *testing.T) {
	for written, tidied := range map[string]string{
		`C:\pasta\nota.pdf`:               "nota.pdf",
		"../../.env":                      "env",
		"a\u202egpj.exe":                  "agpj.exe",
		"  ...  ":                         defaultName,
		strings.Repeat("é", 250) + ".txt": strings.Repeat("é", 196) + ".txt",
	} {
		if name := tidyName(written); name != tidied {
			t.Errorf("%q became %q instead of %q", written, name, tidied)
		}
	}
	if header := Disposition(`ação "1".pdf`); header != `attachment; filename="a__o _1_.pdf"; filename*=UTF-8''a%C3%A7%C3%A3o%20%221%22.pdf` {
		t.Error(header)
	}
}

func TestLinksExpireAndResistChanges(t *testing.T) {
	t.Setenv("APP_ENCRYPTION_KEY", "YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE=")
	id := "018f0000-0000-7000-8000-000000000001"
	now := time.Unix(1_800_000_000, 0)
	token, err := sealLink(id, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if opened, valid := openLink(token, now); !valid || opened != id {
		t.Errorf("opened %q, %v", opened, valid)
	}
	if _, valid := openLink(token, now.Add(2*time.Hour)); valid {
		t.Error("an expired link was accepted")
	}
	if _, valid := openLink("x"+token[1:], now); valid {
		t.Error("a changed link was accepted")
	}
}

func TestAllowedRefusesUnknownContent(t *testing.T) {
	if kind, err := Allowed([]byte("%PDF-1.4\n"), "a.pdf"); err != nil || kind != "application/pdf" {
		t.Error(kind, err)
	}
	if _, err := Allowed([]byte("MZ\x00\x01\x02"), "a.exe"); err == nil {
		t.Error("a program was accepted")
	}
}
