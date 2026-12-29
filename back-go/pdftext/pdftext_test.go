package pdftext

import (
	"bytes"
	"fmt"
	"testing"
)

func written(content, font string, extra ...string) []byte {
	return document(stream("", content), font, extra...)
}

func document(content, font string, extra ...string) []byte {
	objects := append([]string{
		"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1/MediaBox[0 0 595 842]>>",
		"<</Type/Page/Parent 2 0 R/Resources<</Font<</F1 5 0 R>>/XObject<</X 6 0 R>>>>/Contents 4 0 R>>", content, font,
	}, extra...)
	var file bytes.Buffer
	file.WriteString("%PDF-1.4 \n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	start := file.Len()
	fmt.Fprintf(&file, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&file, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&file, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n\n", len(objects)+1, start)
	return file.Bytes()
}

func stream(entries, content string) string {
	return fmt.Sprintf("<<%s/Length %d>>stream\n%s\nendstream", entries, len(content), content)
}

const helvetica = "<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding<</Differences[65/ccedilla]>>>>"

func TestLinesAndSpaces(t *testing.T) {
	content := written(`BT /F1 10 Tf 12 TL 50 700 Td (A\(1\)) Tj (dois) ' [(tr)-20(es)-900(x)] TJ ET BI /W 1 ID (( EI /X Do`,
		helvetica, stream("/Type/XObject/Subtype/Form", "BT /F1 10 Tf 50 100 Td <666F726D> Tj ET"))
	if text, found := Extract("a.pdf", content); !found || text != "\n\nç(1)\ndoistres x\n\nform" {
		t.Errorf("%v %q", found, text)
	}
}

func TestCompositeFonts(t *testing.T) {
	font := "<</Type/Font/Subtype/Type0/BaseFont/X/Encoding/Identity-H/ToUnicode 7 0 R/DescendantFonts[<</DW 500/W[1[600]]>>]>>"
	cmap := "2 beginbfrange <0001> <0002> <0041> <0005> <0006> [<00660069> <00E7>] endbfrange 1 beginbfchar <0003> <0020> endbfchar"
	content := written("BT /F1 10 Tf 50 700 Td <0001000200030006000500FF> Tj ET", font, stream("", ""), stream("", cmap))
	if text, found := Extract("a.pdf", content); !found || text != "\n\nAB çfi" {
		t.Errorf("%v %q", found, text)
	}
}

func TestOtherFilesHaveNoText(t *testing.T) {
	for file, content := range map[string]string{"a.png": "\x89PNG", "a.pdf": "nothing", "b.pdf": "%PDF-1.4\nbroken"} {
		if text, found := Extract(file, []byte(content)); found {
			t.Errorf("%s: %q", file, text)
		}
	}
}
