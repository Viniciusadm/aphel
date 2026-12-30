package files

import (
	"encoding/binary"
	"slices"
	"strings"
)

const (
	officeType    = "application/vnd.openxmlformats-officedocument."
	compoundMagic = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"

	excelClass    = "\x20\x08\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
	oldExcelClass = "\x10\x08\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
	wordClass     = "\x06\x09\x02\x00\x00\x00\x00\x00\xc0\x00\x00\x00\x00\x00\x00\x46"
	slidesClass   = "\x10\x8d\x81\x64\x9b\x4f\xcf\x11\x86\xea\x00\xaa\x00\xb9\x29\xe8"

	sectorShiftAt    = 30
	firstDirectoryAt = 48
	classAt          = 80
	classSize        = 16

	zipName      = 30
	zipSizeAt    = 18
	zipSearch    = 6000
	contentTypes = 49

	brandAt      = 8
	brandsAt     = 16
	smallestBox  = 16
	largestShift = 12
)

var (
	movieBrands = []string{
		"avc1", "dash", "iso2", "iso3", "iso4", "iso5", "iso6", "isom", "mmp4", "mp41", "mp42", "mp4v", "mp71", "MSNV",
		"NDAS", "NDSC", "NSDC", "NDSH", "NDSM", "NDSP", "NDSS", "NDXC", "NDXH", "NDXM", "NDXP", "NDXS", "F4V ", "F4P ",
	}
	drawings = []string{
		"MC0.0\x00", "AC1.2\x00", "AC1.3\x00", "AC1.40", "AC1.50", "AC2.10", "AC2.21", "AC2.22", "AC1001", "AC1002", "AC1003", "AC1004",
		"AC1006", "AC1009", "AC1012", "AC1013", "AC1014", "AC1015", "AC1018", "AC1021", "AC1024", "AC1027", "AC1032", "AC1035",
	}
)

func machO(content string) bool {
	return len(content) >= 4 && (content[1:4] == "\xfa\xed\xfe" && (content[0] == 0xcf || content[0] == 0xce) ||
		content[:3] == "\xfe\xed\xfa" && (content[3] == 0xcf || content[3] == 0xce))
}

func drawing(content string) bool {
	return len(content) >= 6 && slices.Contains(drawings, content[:6])
}

func tagged(content string) bool { return has(content, 0, "II*\x00") || has(content, 0, "MM\x00*") }

func branded(content string, brands []string) bool {
	return len(content) >= brandAt+4 && has(content, 4, "ftyp") && slices.Contains(brands, content[brandAt:brandAt+4])
}

func brandsOf(content string) (major string, compatible []string) {
	if len(content) < smallestBox || !has(content, 4, "ftyp") {
		return "", nil
	}
	size := int(binary.BigEndian.Uint32([]byte(content[:4])))
	if len(content) < size {
		return "", nil
	}
	for at := brandsAt; at+4 <= size/4*4; at += 4 {
		compatible = append(compatible, content[at:at+4])
	}
	return content[brandAt : brandAt+4], compatible
}

func heif(content string) bool {
	major, compatible := brandsOf(content)
	return major == "heic" || major == "heix" || (major == "mif1" || major == "msf1") && slices.Contains(compatible, "heic")
}

func avif(content string) bool {
	major, compatible := brandsOf(content)
	return major == "avif" || major == "avis" || slices.Contains(compatible, "avif") || slices.Contains(compatible, "avis")
}

func compound(content string) string {
	if !has(content, 0, compoundMagic) || len(content) < firstDirectoryAt+4 {
		return ""
	}
	shift := binary.LittleEndian.Uint16([]byte(content[sectorShiftAt:]))
	sector := binary.LittleEndian.Uint32([]byte(content[firstDirectoryAt : firstDirectoryAt+4]))
	if shift > largestShift {
		return ""
	}
	at := (int(sector)+1)<<shift + classAt
	if len(content) < at+classSize {
		return ""
	}
	return content[at : at+classSize]
}

func office(content string) string {
	if !has(content, 0, zipped) || len(content) < zipName {
		return ""
	}
	if folder := folderAt(content, zipName); folder != "" {
		return folder
	}
	if !has(content, zipName, "[Content_Types].xml") && !has(content, zipName, "_rels/.rels") && !has(content, zipName, "docProps") {
		return ""
	}
	at := int(binary.LittleEndian.Uint32([]byte(content[zipSizeAt:zipSizeAt+4]))) + contentTypes
	for range 2 {
		if at = nextEntry(content, at); at < 0 {
			return ""
		}
	}
	if folderAt(content, at) == "" {
		return ""
	}
	if at = nextEntry(content, at+26); at < 0 {
		return ""
	}
	return folderAt(content, at)
}

func folderAt(content string, at int) string {
	for _, folder := range []string{"word/", "ppt/", "xl/"} {
		if has(content, at, folder) {
			return folder
		}
	}
	return ""
}

func nextEntry(content string, start int) int {
	end := min(start+zipSearch, len(content))
	if start >= end {
		return -1
	}
	found := strings.Index(content[start:end], zipped)
	if found < 0 {
		return -1
	}
	return start + found + zipName
}
