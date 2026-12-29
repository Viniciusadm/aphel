package pdftext

import (
	"bytes"
	"io"
	"strings"

	"github.com/ledongthuc/pdf"

	"aphel/text"
)

const (
	largestFile   = 40 << 20
	largestStream = 256 << 20
	mostLetters   = 200_000
	mostPages     = 10_000
	deepestTree   = 64
	farRight      = 100_000
	header        = "%PDF-1.7\n"
	ending        = "%%EOF"
)

func Extract(file string, content []byte) (written string, found bool) {
	if !bytes.HasPrefix(content, []byte("%PDF")) && !strings.HasSuffix(strings.ToLower(file), ".pdf") || len(content) > largestFile {
		return "", false
	}
	defer func() {
		if recover() != nil {
			written, found = "", false
		}
	}()
	tidy := tidied(content)
	source, err := pdf.NewReader(bytes.NewReader(tidy), int64(len(tidy)))
	if err != nil {
		return "", false
	}
	read := &page{end: farRight}
	pages := 0
	walk(source.Trailer().Key("Root").Key("Pages"), pdf.Value{}, pdf.Value{}, 0, func(resources, box, contents pdf.Value) {
		if pages++; pages > mostPages {
			return
		}
		read.fonts = map[string]*font{}
		read.height = box.Index(3).Float64() - box.Index(1).Float64()
		read.read(joined(contents), resources, 0)
	})
	return text.Cut(read.written.String(), mostLetters), true
}

func tidied(content []byte) []byte {
	copied := bytes.Clone(content)
	if len(copied) > len(header) && bytes.HasPrefix(copied, []byte("%PDF")) {
		copy(copied, header)
	}
	if last := bytes.LastIndex(copied, []byte(ending)); last >= 0 {
		return copied[:last+len(ending)]
	}
	return append(copied, "\n"+ending...)
}

func walk(node, resources, box pdf.Value, depth int, visit func(resources, box, contents pdf.Value)) {
	if own := node.Key("Resources"); !own.IsNull() {
		resources = own
	}
	if own := node.Key("MediaBox"); !own.IsNull() {
		box = own
	}
	kids := node.Key("Kids")
	if kids.Kind() != pdf.Array {
		if node.Kind() == pdf.Dict {
			visit(resources, box, node.Key("Contents"))
		}
		return
	}
	for index := 0; index < kids.Len() && depth < deepestTree; index++ {
		walk(kids.Index(index), resources, box, depth+1, visit)
	}
}

func joined(contents pdf.Value) []byte {
	if contents.Kind() == pdf.Stream {
		return contentOf(contents)
	}
	var all []byte
	for index := range contents.Len() {
		all = append(append(all, contentOf(contents.Index(index))...), '\n')
	}
	return all
}

func contentOf(stream pdf.Value) (content []byte) {
	defer func() { _ = recover() }()
	content, _ = io.ReadAll(io.LimitReader(stream.Reader(), largestStream))
	return content
}
