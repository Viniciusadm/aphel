package documents

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"unicode/utf16"

	"aphel/contracts/documents"
	"aphel/organization"
)

const (
	fixedObjects = 5
	pageObjects  = 2
)

type renderer struct{}

func (renderer) Render(ctx context.Context, document *documents.Document) ([]byte, error) {
	pages, err := layout(document)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	product := organization.DefaultProduct
	if profile != nil {
		product = profile.ProductName()
	}
	return assemble(pages, document.Header.Title+" - "+document.Header.Issuer, product), nil
}

func layout(document *documents.Document) ([]string, error) {
	if err := check(document); err != nil {
		return nil, err
	}
	w := newWriter(document.Header)
	for index := range document.Blocks {
		if w.failed {
			break
		}
		w.block(&document.Blocks[index])
	}
	return w.finish()
}

func textString(text string) string {
	var written strings.Builder
	written.WriteString("<FEFF")
	for _, unit := range utf16.Encode([]rune(text)) {
		fmt.Fprintf(&written, "%04X", unit)
	}
	return written.String() + ">"
}

func objectsOf(pages []string, title, product string) []string {
	first := fixedObjects + 1
	kids := make([]string, len(pages))
	for index := range pages {
		kids[index] = fmt.Sprintf("%d 0 R", first+index*pageObjects)
	}
	const face = "<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding >>"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		fmt.Sprintf(face, "Helvetica"),
		fmt.Sprintf(face, "Helvetica-Bold"),
		fmt.Sprintf("<< /Title %s /Producer %[2]s /Creator %[2]s >>", textString(title), textString(product)),
	}
	for index, content := range pages {
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
				pageWidth, pageHeight, first+index*pageObjects+1),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	}
	return objects
}

func assemble(pages []string, title, product string) []byte {
	objects := objectsOf(pages, title, product)
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = output.Len()
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	start := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R /Info 5 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return output.Bytes()
}
