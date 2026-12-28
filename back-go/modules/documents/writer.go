package documents

import (
	"fmt"
	"strings"

	"aphel/contracts/documents"
	"aphel/fault"
)

const (
	pageWidth     float32 = 595.28
	pageHeight    float32 = 841.89
	margin        float32 = 56
	contentTop            = pageHeight - 100
	contentBottom float32 = 64
	contentWidth          = pageWidth - 2*margin
	bodySize      float32 = 10.5
	bodyLeading   float32 = 15
	tableSize     float32 = 9.5
	tableLeading  float32 = 13
	cellPadding   float32 = 5
	footerSize    float32 = 8.5
	inked         float32 = 0.13
	muted         float32 = 0.45
	mostPages             = 1000
	bullet                = 0x95
)

type writer struct {
	header  documents.Header
	pages   []string
	content strings.Builder
	y       float32
	started bool
	failed  bool
}

func newWriter(header documents.Header) *writer {
	w := &writer{header: header, y: contentTop}
	w.startPage()
	return w
}

func (w *writer) closePage() {
	if w.content.Len() > 0 {
		w.pages = append(w.pages, w.content.String())
		w.content.Reset()
	}
}

func (w *writer) startPage() {
	w.closePage()
	w.y, w.started = contentTop, false
	if len(w.pages) >= mostPages {
		w.failed = true
		return
	}
	title, subtitle := encode(w.header.Title), encode(w.header.Subtitle)
	right := pageWidth - margin
	w.text(margin, pageHeight-58, bold, 13, inked, encode(w.header.Issuer))
	w.text(right-bold.measure(title, 10), pageHeight-54, bold, 10, inked, title)
	w.text(right-regular.measure(subtitle, footerSize), pageHeight-66, regular, footerSize, muted, subtitle)
	w.line(margin, pageHeight-76, right, 0.75, 0.8)
}

func (w *writer) ensure(height float32) bool {
	if w.y-height < contentBottom && w.started {
		w.startPage()
		return true
	}
	return false
}

func (w *writer) text(x, y float32, chosen font, size, gray float32, letters []byte) {
	if !w.failed && len(letters) > 0 {
		fmt.Fprintf(&w.content, "BT /%s %.2f Tf %.3f g %.2f %.2f Td <%s> Tj ET\n", chosen.resource(), size, gray, x, y, hexadecimal(letters))
	}
}

func (w *writer) line(from, y, to, gray, width float32) {
	if !w.failed {
		fmt.Fprintf(&w.content, "%.3f G %.2f w %.2f %.2f m %.2f %.2f l S\n", gray, width, from, y, to, y)
	}
}

func (w *writer) fill(x, y, width, height, gray float32) {
	if !w.failed {
		fmt.Fprintf(&w.content, "%.3f g %.2f %.2f %.2f %.2f re f\n", gray, x, y, width, height)
	}
}

func (w *writer) words(x, baseline float32, line []word, size float32) {
	for _, one := range line {
		for _, piece := range one.pieces {
			w.text(x, baseline, piece.font, size, inked, piece.letters)
			x += piece.font.measure(piece.letters, size)
		}
		x += one.space
	}
}

func (w *writer) flow(x, width float32, spans []documents.Span, size, leading float32) {
	if w.failed {
		return
	}
	for _, line := range wrap(wordsOf(spans, size), width, size) {
		w.ensure(leading)
		w.words(x, w.y-size, line, size)
		w.y -= leading
		w.started = true
	}
}

func (w *writer) block(block *documents.Block) {
	switch block.Kind {
	case documents.Heading:
		w.heading(block)
	case documents.Paragraph:
		for _, line := range block.Lines {
			w.flow(margin, contentWidth, line, bodySize, bodyLeading)
		}
		w.y -= 8
	case documents.List:
		for _, item := range block.Items {
			w.ensure(bodyLeading)
			w.text(margin+4, w.y-bodySize, regular, bodySize, inked, []byte{bullet})
			w.flow(margin+16, contentWidth-16, item, bodySize, bodyLeading)
			w.y -= 2
		}
		w.y -= 6
	case documents.TableKind:
		w.table(block.Table)
	case documents.Field:
		w.flow(margin, contentWidth, []documents.Span{{Text: block.Label + ": ", Bold: true}, {Text: block.Value}}, bodySize, bodyLeading)
	case documents.Gap:
		w.y -= 8
	case documents.PageBreak:
		if w.started {
			w.startPage()
		}
	case documents.Rule:
		w.ensure(16)
		w.y -= 6
		w.line(margin, w.y, pageWidth-margin, 0.8, 0.6)
		w.y -= 10
		w.started = true
	}
}

func (w *writer) heading(block *documents.Block) {
	size := float32(12)
	switch block.Level {
	case 1:
		size = 18
	case 2:
		size = 14
	}
	if w.started {
		w.y -= size * 0.6
	}
	w.ensure(size*1.35 + bodyLeading*2)
	spans := make([]documents.Span, len(block.Spans))
	for index, span := range block.Spans {
		spans[index] = documents.Span{Text: span.Text, Bold: true}
	}
	w.flow(margin, contentWidth, spans, size, size*1.35)
	w.y -= 4
}

func (w *writer) finish() ([]string, error) {
	if w.failed {
		return nil, fault.New(fault.Validation, "", "document exceeds the page limit")
	}
	w.closePage()
	for index := range w.pages {
		label := encode(fmt.Sprintf("%s %d %s %d", w.header.PageLabel, index+1, w.header.PageOfLabel, len(w.pages)))
		x := (pageWidth - regular.measure(label, footerSize)) / 2
		w.pages[index] += fmt.Sprintf("BT /F1 8.50 Tf %.3f g %.2f 36.00 Td <%s> Tj ET\n", muted, x, hexadecimal(label))
	}
	return w.pages, nil
}
