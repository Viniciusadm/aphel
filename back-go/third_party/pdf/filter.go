package pdf

import (
	"bufio"
	"compress/lzw"
	"compress/zlib"
	"encoding/ascii85"
	"errors"
	"fmt"
	"io"

	earlylzw "golang.org/x/image/tiff/lzw"
)

const (
	noPredictor   = 1
	tiffPredictor = 2
	pngPredictor  = 10
	maxSamples    = 32
)

func applyFilter(rd io.Reader, name string, param Value) io.Reader {
	switch name {
	case "FlateDecode":
		zr, err := zlib.NewReader(rd)
		if err != nil {
			panic(err)
		}
		return predicted(zr, param)
	case "LZWDecode":
		if early := param.Key("EarlyChange"); early.Kind() == Integer && early.Int64() == 0 {
			return predicted(lzw.NewReader(rd, lzw.MSB, 8), param)
		}
		return predicted(earlylzw.NewReader(rd, earlylzw.MSB, 8), param)
	case "ASCII85Decode":
		return ascii85.NewDecoder(newAlphaReader(rd))
	case "ASCIIHexDecode":
		return &hexReader{r: bufio.NewReader(rd)}
	case "RunLengthDecode":
		return &runReader{r: bufio.NewReader(rd)}
	}
	panic("unknown filter " + name)
}

func usual(param Value, key string, value int64) int64 {
	if written := param.Key(key); written.Kind() == Integer {
		return written.Int64()
	}
	return value
}

func predicted(rd io.Reader, param Value) io.Reader {
	predictor := usual(param, "Predictor", noPredictor)
	if predictor == noPredictor {
		return rd
	}
	columns, colors, bits := usual(param, "Columns", 1), usual(param, "Colors", 1), usual(param, "BitsPerComponent", 8)
	if columns < 1 || columns > maxPredictorColumns || colors < 1 || colors > maxSamples || bits < 1 || bits > 16 {
		panic(fmt.Errorf("invalid predictor of %d columns, %d colors and %d bits", columns, colors, bits))
	}
	if predictor != tiffPredictor && predictor < pngPredictor || predictor == tiffPredictor && bits != 8 {
		panic(fmt.Errorf("unsupported predictor %d of %d bits", predictor, bits))
	}
	size := (columns*colors*bits + 7) / 8
	return &rowReader{r: rd, tiff: predictor == tiffPredictor, pixel: max(1, int(colors*bits/8)), row: make([]byte, size), above: make([]byte, size)}
}

type rowReader struct {
	r          io.Reader
	tiff       bool
	pixel      int
	row, above []byte
	pend       []byte
}

func (r *rowReader) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	if len(r.pend) == 0 {
		if err := r.next(); err != nil {
			return 0, err
		}
	}
	n := copy(b, r.pend)
	r.pend = r.pend[n:]
	return n, nil
}

func (r *rowReader) next() error {
	kind := []byte{1}
	if !r.tiff {
		if _, err := io.ReadFull(r.r, kind); err != nil {
			return err
		}
	}
	r.row, r.above = r.above, r.row
	n, err := io.ReadFull(r.r, r.row)
	if n == 0 {
		if err == nil {
			err = io.EOF
		}
		return err
	}
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	clear(r.row[n:])
	for index := range r.row {
		var left, corner byte
		if index >= r.pixel {
			left, corner = r.row[index-r.pixel], r.above[index-r.pixel]
		}
		above := r.above[index]
		switch kind[0] {
		case 1:
			r.row[index] += left
		case 2:
			r.row[index] += above
		case 3:
			r.row[index] += byte((int(left) + int(above)) / 2)
		case 4:
			r.row[index] += paeth(int(left), int(above), int(corner))
		}
	}
	r.pend = r.row[:n]
	return nil
}

func paeth(left, above, corner int) byte {
	away := func(value int) int { return max(left+above-corner-value, value-left-above+corner) }
	switch {
	case away(left) <= away(above) && away(left) <= away(corner):
		return byte(left)
	case away(above) <= away(corner):
		return byte(above)
	}
	return byte(corner)
}

type hexReader struct {
	r    *bufio.Reader
	done bool
}

func (h *hexReader) digit() (value byte, found bool) {
	for !h.done {
		letter, err := h.r.ReadByte()
		switch {
		case err != nil || letter == '>':
			h.done = true
		case letter >= '0' && letter <= '9':
			return letter - '0', true
		case letter >= 'a' && letter <= 'f':
			return letter - 'a' + 10, true
		case letter >= 'A' && letter <= 'F':
			return letter - 'A' + 10, true
		}
	}
	return 0, false
}

func (h *hexReader) Read(b []byte) (int, error) {
	for n := range b {
		high, found := h.digit()
		if !found {
			return n, io.EOF
		}
		low, _ := h.digit()
		b[n] = high<<4 | low
	}
	return len(b), nil
}

type runReader struct {
	r        *bufio.Reader
	left     int
	repeated bool
	value    byte
}

func (r *runReader) Read(b []byte) (int, error) {
	for n := range b {
		if r.left == 0 {
			length, err := r.r.ReadByte()
			if err != nil || length == 128 {
				return n, io.EOF
			}
			if r.repeated = length > 128; !r.repeated {
				r.left = int(length) + 1
			} else {
				r.left = 257 - int(length)
				if r.value, err = r.r.ReadByte(); err != nil {
					return n, io.EOF
				}
			}
		}
		if !r.repeated {
			value, err := r.r.ReadByte()
			if err != nil {
				return n, io.EOF
			}
			r.value = value
		}
		b[n] = r.value
		r.left--
	}
	return len(b), nil
}
