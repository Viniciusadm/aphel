package certificates

import (
	"encoding/asn1"
	"slices"
)

const (
	constructed = 0x20
	deepest     = 32
	endOfParts  = "\x00\x00"
)

func plain(file []byte) []byte {
	if converted, rest, ok := definite(file, 0); ok && len(rest) == 0 {
		return converted
	}
	return file
}

func definite(ber []byte, depth int) (der, rest []byte, ok bool) {
	if len(ber) < 2 || depth > deepest || ber[0]&0x1F == 0x1F {
		return nil, nil, false
	}
	tag, inside, endless := ber[0], ber[2:], ber[1] == longLength
	if !endless {
		_, size, length, known := header(ber)
		if !known || size+length > len(ber) {
			return nil, nil, false
		}
		inside, rest = ber[size:size+length], ber[size+length:]
	}
	if tag&constructed == 0 {
		return ber[:len(ber)-len(rest)], rest, !endless
	}
	joined := tag == tagOctetString|constructed
	var content []byte
	for endless || len(inside) > 0 {
		if endless && len(inside) >= 2 && string(inside[:2]) == endOfParts {
			rest = inside[2:]
			break
		}
		part, left, known := definite(inside, depth+1)
		if !known {
			return nil, nil, false
		}
		if joined {
			_, size, _, _ := header(part)
			part = part[size:]
		}
		content, inside = append(content, part...), left
	}
	if joined {
		tag = tagOctetString
	}
	encoded, err := asn1.Marshal(asn1.RawValue{Class: int(tag >> 6), Tag: int(tag & 0x1F), IsCompound: tag&constructed != 0, Bytes: content})
	return slices.Clip(encoded), rest, err == nil
}
