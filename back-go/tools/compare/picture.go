package main

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strings"

	_ "golang.org/x/image/webp"
)

const (
	surroundings   = 60
	colorTolerance = 2 << 8
)

func samePicture(left, right []byte) bool {
	before, first, err := image.Decode(bytes.NewReader(left))
	if err != nil {
		return false
	}
	after, second, err := image.Decode(bytes.NewReader(right))
	if err != nil || first != second || before.Bounds() != after.Bounds() {
		return false
	}
	area := before.Bounds()
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if !closeColors(before, after, x, y) {
				return false
			}
		}
	}
	return true
}

func closeColors(left, right image.Image, x, y int) bool {
	var before, after [4]uint32
	before[0], before[1], before[2], before[3] = left.At(x, y).RGBA()
	after[0], after[1], after[2], after[3] = right.At(x, y).RGBA()
	return !slices.ContainsFunc([]int{0, 1, 2, 3}, func(at int) bool {
		return max(before[at], after[at])-min(before[at], after[at]) > colorTolerance
	})
}

func (m *Matcher) firstDifference(path, left, right string) Difference {
	before, after := tokenize(left), tokenize(right)
	at := 0
	for at < min(len(before), len(after)) && m.equal(before[at], after[at]) {
		at++
	}
	left, right = remaining(before, at), remaining(after, at)
	same := 0
	for same < min(len(left), len(right)) && left[same] == right[same] {
		same++
	}
	same = max(0, same-surroundings)
	return Difference{path, strings.ToValidUTF8(left[same:], ""), strings.ToValidUTF8(right[same:], "")}
}

func (m *Matcher) equal(left, right token) bool {
	if left.kind != right.kind {
		return false
	}
	return left.text == right.text || left.kind != literal && m.Text(left.text, right.text)
}

func remaining(tokens []token, from int) string {
	var written strings.Builder
	for _, part := range tokens[from:] {
		written.WriteString(part.text)
	}
	return written.String()
}
