package files

import "strings"

type mark struct {
	at   int
	text string
}

type signature struct {
	kind    string
	least   int
	marks   []mark
	matches func(string) bool
}

func (s signature) found(content string) bool {
	if len(content) < s.least {
		return false
	}
	for _, expected := range s.marks {
		if !has(content, expected.at, expected.text) {
			return false
		}
	}
	return s.matches == nil || s.matches(content)
}

func has(content string, at int, text string) bool {
	return len(content) >= at && strings.HasPrefix(content[at:], text)
}

func magic(kind, text string) signature { return signature{kind: kind, marks: []mark{{0, text}}} }

func placed(kind string, marks ...mark) signature { return signature{kind: kind, marks: marks} }

func judged(kind string, matches func(string) bool) signature {
	return signature{kind: kind, matches: matches}
}

func (s signature) atLeast(size int) signature {
	s.least = size
	return s
}

const (
	refused = ""
	zipped  = "PK\x03\x04"
	isoBox  = "\x00\x00\x00\x0c"
)

var signatures = []signature{
	magic(refused, "\x00asm\x01\x00\x00\x00"),
	magic(refused, "\x7fELF").atLeast(53),
	magic(refused, "MZ"),
	magic(refused, "\xca\xfe\xba\xbe").atLeast(8),
	magic(refused, "BC"),
	judged(refused, machO),
	placed(refused, mark{0, "dex\n"}, mark{36, "p"}),
	placed(refused, mark{0, "dey\n"}, mark{40, "dex\n"}, mark{76, "p"}).atLeast(101),
	magic(refused, "\x30\x82").atLeast(3),
	magic(refused, "\x64\x86").atLeast(3),
	magic(refused, "\x4c\x01").atLeast(3),
	magic(refused, "\x00\x02").atLeast(3),
	magic(refused, "-----BEGIN ").atLeast(12),
	magic(refused, "QFI\xfb").atLeast(5),
	placed(refused, mark{0, zipped}, mark{30, "mimetypeapplication/epub+zip"}),
	placed(refused, mark{60, "BOOKMOBI"}),
	magic("image/jpeg", "\xff\xd8\xff"),
	magic(refused, isoBox+"jP  \r\n\x87\n\x00"),
	magic("image/png", "\x89PNG"),
	magic("image/gif", "GIF"),
	placed("image/webp", mark{8, "WEBP"}),
	judged(refused, func(content string) bool { return tagged(content) && has(content, 8, "CR\x02") }),
	judged("image/tiff", func(content string) bool {
		return len(content) > 9 && tagged(content) && content[8] != 'C' && content[9] != 'R'
	}),
	magic("image/bmp", "BM"),
	magic(refused, "II\xbc"),
	magic(refused, "8BPS"),
	magic(refused, "\x00\x00\x01\x00"),
	judged("image/heif", heif),
	judged("image/avif", avif),
	magic(refused, "\xff\x0a").atLeast(3),
	magic(refused, isoBox+"JXL \r\n\x87\n").atLeast(13),
	placed(refused, mark{0, zipped}, mark{30, "mimetypeimage/openraster"}).atLeast(58),
	placed(refused, mark{0, "AT&TFORM"}, mark{12, "DJV"}),
	judged(refused, drawing),
	judged("video/mp4", func(content string) bool { return branded(content, movieBrands) }),
	placed(refused, mark{4, "ftypM4V"}),
	magic(refused, "\x1aE\xdf\xa3").atLeast(257),
	placed(refused, mark{4, "ftypqt  "}).atLeast(16),
	placed(refused, mark{4, "moov"}).atLeast(16),
	placed(refused, mark{4, "mdat"}).atLeast(16),
	placed(refused, mark{12, "mdat"}),
	placed(refused, mark{0, "RIFF"}, mark{8, "AVI"}),
	magic(refused, "\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9"),
	judged(refused, func(content string) bool {
		return len(content) > 3 && has(content, 0, "\x00\x00\x01") && content[3] >= 0xb0 && content[3] <= 0xbf
	}),
	magic(refused, "FLV\x01"),
	magic(refused, "MThd"),
	magic("audio/mpeg", "ID3"),
	magic("audio/mpeg", "\xff\xfb").atLeast(3),
	magic("audio/mpeg", "\xff\xf3").atLeast(3),
	magic("audio/mpeg", "\xff\xf2").atLeast(3),
	placed(refused, mark{4, "ftypM4A"}),
	magic(refused, "M4A ").atLeast(11),
	placed(refused, mark{0, "OggS"}, mark{28, "OpusHead"}),
	magic("audio/ogg", "OggS"),
	magic(refused, "fLaC"),
	placed("audio/x-wav", mark{0, "RIFF"}, mark{8, "WAVE"}),
	magic(refused, "#!AMR\n").atLeast(12),
	magic(refused, "\xff\xf1"),
	magic(refused, "\xff\xf9"),
	placed(refused, mark{0, "FORM"}, mark{8, "AIFF"}),
	magic(refused, "DSD ").atLeast(5),
	magic(refused, "MAC ").atLeast(5),
	magic(refused, "wOFF\x00\x01\x00\x00"),
	magic(refused, "wOF2\x00\x01\x00\x00"),
	magic(refused, "\x00\x01\x00\x00\x00"),
	magic(refused, "OTTO\x00"),
	judged("application/msword", func(content string) bool { return compound(content) == wordClass }),
	judged(officeType+"wordprocessingml.document", func(content string) bool { return office(content) == "word/" }),
	judged("application/vnd.ms-excel", func(content string) bool {
		class := compound(content)
		return class == excelClass || class == oldExcelClass
	}),
	judged(officeType+"spreadsheetml.sheet", func(content string) bool { return office(content) == "xl/" }),
	judged("application/vnd.ms-powerpoint", func(content string) bool { return compound(content) == slidesClass }),
	judged(officeType+"presentationml.presentation", func(content string) bool { return office(content) == "ppt/" }),
	openDocument("text"),
	openDocument("spreadsheet"),
	openDocument("presentation"),
	magic("application/zip", zipped),
	magic("application/zip", "PK\x05\x06"),
	magic("application/zip", "PK\x07\x08"),
	magic("application/zip", "PK00PK\x03\x04"),
	placed(refused, mark{257, "ustar"}),
	magic(refused, "PAR2\x00PKT").atLeast(9),
	magic(refused, "Rar!\x1a\x07\x00"),
	magic(refused, "Rar!\x1a\x07\x01"),
	magic(refused, "\x1f\x8b\x08"),
	magic(refused, "BZh"),
	magic(refused, "BZ3v1"),
	magic(refused, "7z\xbc\xaf\x27\x1c"),
	magic(refused, "\xfd7zXZ\x00"),
	judged("application/pdf", func(content string) bool {
		return strings.Contains(content[:min(len(content), sniffed)], "%PDF")
	}),
	magic(refused, "CWS"),
	magic(refused, "FWS"),
	magic("application/rtf", `{\rtf`),
	placed(refused, mark{34, "LP"}, mark{8, "\x02\x00\x01"}),
	placed(refused, mark{34, "LP"}, mark{8, "\x01\x00\x00"}),
	placed(refused, mark{34, "LP"}, mark{8, "\x02\x00\x02"}),
	magic(refused, "%!"),
	magic(refused, "SQLi"),
	magic(refused, "NES\x1a"),
	magic(refused, "Cr24"),
	magic(refused, "MSCF"),
	magic(refused, "ISc("),
	magic(refused, "!<arch>"),
	magic(refused, "\x1f\xa0"),
	magic(refused, "\x1f\x9d"),
	magic(refused, "LZIP"),
	magic(refused, "\xed\xab\xee\xdb").atLeast(97),
	placed(refused, mark{128, "DICM"}),
	magic(refused, "\x28\xb5\x2f\xfd"),
	magic(refused, "\x04\x22\x4d\x18"),
	magic(refused, compoundMagic),
	magic(refused, "\xc7\x71"),
	magic(refused, "\x71\xc7"),
	magic(refused, "070701").atLeast(7),
	magic(refused, "#!").atLeast(3),
}

func openDocument(kind string) signature {
	return placed("application/vnd.oasis.opendocument."+kind, mark{0, zipped}, mark{30, "mimetype"}, mark{50, "vnd.oasis.opendocument." + kind})
}
