package sheet

import (
	"bytes"
	"encoding/binary"
	"errors"
	"unicode/utf16"
)

const (
	compoundHeader      = 512
	lastSector          = 0xFFFFFFFA
	listedTables        = 109
	entrySize           = 128
	wholeStream    byte = 2
	rootEntry      byte = 5
)

var (
	compoundMark = []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1")

	errDamaged = errors.New("the workbook is damaged")
	little     = binary.LittleEndian
)

type compound struct {
	content       []byte
	sector, small int
	table, shorts []uint32
	inner         []byte
	cutoff        uint32
	entries       []byte
}

func openCompound(content []byte) (*compound, error) {
	if len(content) < compoundHeader {
		return nil, errDamaged
	}
	sector, small := little.Uint16(content[30:]), little.Uint16(content[32:])
	if sector < 7 || sector > 16 || small >= sector {
		return nil, errDamaged
	}
	c := &compound{content: content, sector: 1 << sector, small: 1 << small, cutoff: little.Uint32(content[56:])}
	c.table = c.allocation()
	c.entries = c.chain(little.Uint32(content[48:]))
	c.shorts = numbers(c.chain(little.Uint32(content[60:])))
	if len(c.entries) < entrySize || c.entries[66] != rootEntry {
		return nil, errDamaged
	}
	c.inner = c.chain(little.Uint32(c.entries[116:]))
	return c, nil
}

func (c *compound) at(sector uint32) []byte {
	from := (int(sector) + 1) * c.sector
	if sector >= lastSector || from >= len(c.content) {
		return nil
	}
	return c.content[from:min(from+c.sector, len(c.content))]
}

func numbers(content []byte) []uint32 {
	found := make([]uint32, len(content)/4)
	for index := range found {
		found[index] = little.Uint32(content[index*4:])
	}
	return found
}

func (c *compound) allocation() []uint32 {
	listed := numbers(c.content[76 : 76+listedTables*4])
	next := little.Uint32(c.content[68:])
	for range len(c.content) / c.sector {
		more := numbers(c.at(next))
		if len(more) == 0 {
			break
		}
		listed, next = append(listed, more[:len(more)-1]...), more[len(more)-1]
	}
	var table []uint32
	for _, sector := range listed[:min(len(listed), len(c.content)/c.sector+listedTables)] {
		table = append(table, numbers(c.at(sector))...)
	}
	return table
}

func (c *compound) chain(sector uint32) []byte {
	var whole []byte
	for range len(c.content)/c.sector + 1 {
		part := c.at(sector)
		if part == nil {
			break
		}
		whole = append(whole, part...)
		if int(sector) >= len(c.table) {
			break
		}
		sector = c.table[sector]
	}
	return whole
}

func (c *compound) shortChain(sector uint32) []byte {
	var whole []byte
	for range len(c.shorts) + 1 {
		from := int(sector) * c.small
		if sector >= lastSector || from >= len(c.inner) {
			break
		}
		whole = append(whole, c.inner[from:min(from+c.small, len(c.inner))]...)
		if int(sector) >= len(c.shorts) {
			break
		}
		sector = c.shorts[sector]
	}
	return whole
}

func (c *compound) stream(name string) []byte {
	units := utf16.Encode([]rune(name + "\x00"))
	wanted := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		wanted = little.AppendUint16(wanted, unit)
	}
	for from := 0; from+entrySize <= len(c.entries); from += entrySize {
		entry := c.entries[from : from+entrySize]
		if entry[66] != wholeStream || !bytes.HasPrefix(entry, wanted) {
			continue
		}
		start, size := little.Uint32(entry[116:]), little.Uint32(entry[120:])
		read := c.chain
		if size < c.cutoff {
			read = c.shortChain
		}
		content := read(start)
		return content[:min(int(size), len(content))]
	}
	return nil
}
