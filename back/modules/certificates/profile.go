package certificates

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/module"
	"aphel/payload"
	"aphel/text"
)

const (
	identityPoint = "certificates.identity"
	usualPriority = 100

	tagObjectID       = 0x06
	tagOctetString    = 0x04
	tagUTF8String     = 0x0C
	tagPrintable      = 0x13
	tagIA5String      = 0x16
	tagExplicitZero   = 0xA0
	longLength        = 0x80
	longestLengthSize = 4
)

type extract struct {
	OID    string  `json:"oid"`
	Start  int     `json:"start,default"`
	Length *int    `json:"length"`
	Digits *int    `json:"digits"`
	Format *string `json:"date_format"`
}

type profile struct {
	Kind        string   `json:"kind"`
	Priority    *int64   `json:"priority"`
	Identifier  string   `json:"identifier"`
	Document    string   `json:"document"`
	Holder      extract  `json:"holder"`
	Name        *extract `json:"responsible_name"`
	Responsible *extract `json:"responsible_document"`
	Birth       *extract `json:"responsible_birth"`
	StripNumber bool     `json:"strip_common_name_number,default"`
}

func (p *profile) order() int64 {
	if p.Priority == nil {
		return usualPriority
	}
	return *p.Priority
}

func profiles(ctx context.Context) ([]profile, error) {
	contributed, err := module.Contributions(ctx, identityPoint)
	if err != nil {
		return nil, err
	}
	var known []profile
	for _, contribution := range contributed {
		var read profile
		if payload.DecodeValues(contribution.Data, &read, "certificate identity") == nil {
			known = append(known, read)
		}
	}
	slices.SortStableFunc(known, func(left, right profile) int {
		return cmp.Or(cmp.Compare(left.order(), right.order()), cmp.Compare(left.Kind, right.Kind))
	})
	return known, nil
}

func encodedOID(dotted string) []byte {
	var parts []uint64
	for part := range strings.SplitSeq(dotted, ".") {
		number, err := strconv.ParseUint(part, 10, 63)
		if err != nil {
			return nil
		}
		parts = append(parts, number)
	}
	if len(parts) < 2 {
		return nil
	}
	var body []byte
	for _, number := range append([]uint64{parts[0]*40 + parts[1]}, parts[2:]...) {
		chunk := []byte{byte(number & 0x7F)}
		for left := number >> 7; left > 0; left >>= 7 {
			chunk = append(chunk, byte(left&0x7F)|0x80)
		}
		slices.Reverse(chunk)
		body = append(body, chunk...)
	}
	if len(body) >= longLength {
		return nil
	}
	return append([]byte{tagObjectID, byte(len(body))}, body...)
}

func header(der []byte) (tag byte, size, length int, ok bool) {
	if len(der) < 2 {
		return 0, 0, 0, false
	}
	if der[1]&longLength == 0 {
		return der[0], 2, int(der[1]), true
	}
	count := int(der[1] &^ longLength)
	if count == 0 || count > longestLengthSize || len(der) < 2+count {
		return 0, 0, 0, false
	}
	for _, octet := range der[2 : 2+count] {
		length = length<<8 | int(octet)
	}
	return der[0], 2 + count, length, true
}

func otherName(der []byte, oid string) string {
	encoded := encodedOID(oid)
	at := bytes.Index(der, encoded)
	if encoded == nil || at < 0 {
		return ""
	}
	rest := der[at+len(encoded):]
	tag, size, length, ok := header(rest)
	if ok && tag == tagExplicitZero {
		rest = rest[size:]
		tag, size, length, ok = header(rest)
	}
	if !ok || !slices.Contains([]byte{tagOctetString, tagUTF8String, tagPrintable, tagIA5String}, tag) || size+length > len(rest) {
		return ""
	}
	letters := make([]rune, length)
	for index, octet := range rest[size : size+length] {
		letters[index] = rune(octet)
	}
	return strings.TrimSpace(string(letters))
}

func (e *extract) text(der []byte) *string {
	if e == nil {
		return nil
	}
	letters := []rune(otherName(der, e.OID))
	end := len(letters)
	if e.Length != nil {
		end = e.Start + *e.Length
	}
	if len(letters) == 0 || e.Start < 0 || e.Start > end || end > len(letters) {
		return nil
	}
	found := string(letters[e.Start:end])
	if e.Digits != nil {
		found = text.Digits(found)
		if len(found) != *e.Digits || strings.Trim(found, "0") == "" {
			return nil
		}
	}
	if found == "" {
		return nil
	}
	return &found
}

var layouts = strings.NewReplacer("%d", "02", "%m", "01", "%Y", "2006", "%y", "06")

func (e *extract) date(der []byte) *time.Time {
	found := e.text(der)
	if found == nil || e.Format == nil {
		return nil
	}
	date, err := time.Parse(layouts.Replace(*e.Format), *found)
	if err != nil {
		return nil
	}
	return &date
}
