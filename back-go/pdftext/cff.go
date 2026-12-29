package pdftext

import (
	"encoding/binary"
	"strings"
	"sync"
)

const (
	charsetOperator  = 15
	encodingOperator = 16
	glyphsOperator   = 17
	knownCharsets    = 2
	knownEncodings   = 1
	supplement       = 0x80
	noGlyph          = ".notdef"
)

var (
	standardNames = sync.OnceValue(func() []string { return strings.Fields(namesFile) })
	standardCodes = [][3]int{
		{32, 126, 1}, {161, 175, 96}, {177, 180, 111}, {182, 189, 115}, {191, 191, 123}, {193, 200, 124}, {202, 203, 132}, {205, 208, 134},
		{225, 225, 138}, {227, 227, 139}, {232, 235, 140}, {241, 241, 144}, {245, 245, 145}, {248, 251, 146},
	}
)

type compact struct {
	content []byte
	names   [][]byte
	charset []int
}

func compactCodes(content []byte) (codes map[int]string) {
	defer func() {
		if recover() != nil {
			codes = nil
		}
	}()
	c := &compact{content: content}
	_, at := c.index(int(content[2]))
	tops, at := c.index(at)
	c.names, _ = c.index(at)
	top := operatorsOf(tops[0])
	glyphs, _ := c.index(top[glyphsOperator])
	c.readCharset(top[charsetOperator], len(glyphs))
	return c.codes(top[encodingOperator])
}

func (c *compact) short(at int) int { return int(binary.BigEndian.Uint16(c.content[at:])) }

func (c *compact) index(at int) (items [][]byte, after int) {
	count := c.short(at)
	if count == 0 {
		return nil, at + 2
	}
	size := int(c.content[at+2])
	offset := func(position int) int {
		value := 0
		for _, part := range c.content[at+3+position*size : at+3+(position+1)*size] {
			value = value<<8 | int(part)
		}
		return value
	}
	base := at + 2 + (count+1)*size
	for position := range count {
		items = append(items, c.content[base+offset(position):base+offset(position+1)])
	}
	return items, base + offset(count)
}

func operatorsOf(content []byte) map[int]int {
	found, operand := map[int]int{}, 0
	for at := 0; at < len(content); {
		first := int(content[at])
		at++
		switch {
		case first == 12:
			at++
			operand = 0
		case first < 22:
			found[first], operand = operand, 0
		case first == 28:
			operand = int(int16(binary.BigEndian.Uint16(content[at:])))
			at += 2
		case first == 29:
			operand = int(int32(binary.BigEndian.Uint32(content[at:])))
			at += 4
		case first == 30:
			for content[at]&0x0F != 0x0F {
				at++
			}
			at++
		case first >= 32 && first <= 246:
			operand = first - 139
		case first >= 247 && first <= 250:
			operand = (first-247)*256 + int(content[at]) + 108
			at++
		case first >= 251 && first <= 254:
			operand = -(first-251)*256 - int(content[at]) - 108
			at++
		}
	}
	return found
}

func (c *compact) readCharset(at, glyphs int) {
	c.charset = append(make([]int, 0, glyphs), 0)
	if at <= knownCharsets {
		for name := 1; at == 0 && name < glyphs; name++ {
			c.charset = append(c.charset, name)
		}
		return
	}
	format := c.content[at]
	at++
	for len(c.charset) < glyphs {
		name, left := c.short(at), 0
		at += 2
		switch format {
		case 1:
			left = int(c.content[at])
			at++
		case 2:
			left = c.short(at)
			at += 2
		}
		for offset := 0; offset <= left && len(c.charset) < glyphs; offset++ {
			c.charset = append(c.charset, name+offset)
		}
	}
}

func (c *compact) name(id int) string {
	standard := standardNames()
	switch {
	case id < len(standard):
		return standard[id]
	case id-len(standard) < len(c.names):
		return string(c.names[id-len(standard)])
	}
	return noGlyph
}

func (c *compact) codes(at int) map[int]string {
	found := map[int]string{}
	assign := func(code, id int) {
		if name := c.name(id); name != noGlyph && code < 256 {
			found[code] = name
		}
	}
	if at <= knownEncodings {
		present := map[int]bool{}
		for _, id := range c.charset {
			present[id] = true
		}
		for _, run := range standardCodes {
			for code := run[0]; at == 0 && code <= run[1]; code++ {
				if id := run[2] + code - run[0]; present[id] {
					assign(code, id)
				}
			}
		}
		return found
	}
	format, count, glyph := c.content[at], int(c.content[at+1]), 1
	at += 2
	for range count {
		code, left := int(c.content[at]), 0
		at++
		if format&^supplement == 1 {
			left = int(c.content[at])
			at++
		}
		for offset := 0; offset <= left && glyph < len(c.charset); offset++ {
			assign(code+offset, c.charset[glyph])
			glyph++
		}
	}
	if format&supplement != 0 {
		for position := range int(c.content[at]) {
			assign(int(c.content[at+1+position*3]), c.short(at+2+position*3))
		}
	}
	return found
}
