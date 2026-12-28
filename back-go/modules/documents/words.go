package documents

import (
	"unicode"

	"aphel/contracts/documents"
)

type piece struct {
	letters []byte
	font    font
}

type word struct {
	pieces []piece
	width  float32
	space  float32
}

func (w *word) push(letter byte, chosen font, size float32) {
	if last := len(w.pieces) - 1; last >= 0 && w.pieces[last].font == chosen {
		w.pieces[last].letters = append(w.pieces[last].letters, letter)
	} else {
		w.pieces = append(w.pieces, piece{[]byte{letter}, chosen})
	}
	w.width += chosen.advance(letter, size)
}

func (w *word) split(longest, size float32) []word {
	var parts []word
	var current word
	for _, piece := range w.pieces {
		for _, letter := range piece.letters {
			if current.width+piece.font.advance(letter, size) > longest && len(current.pieces) > 0 {
				parts = append(parts, current)
				current = word{}
			}
			current.push(letter, piece.font, size)
		}
	}
	current.space = w.space
	return append(parts, current)
}

func wordsOf(spans []documents.Span, size float32) []word {
	var words []word
	var current word
	for _, span := range spans {
		chosen := font(span.Bold)
		for _, letter := range span.Text {
			switch {
			case unicode.IsSpace(letter):
				space := chosen.advance(' ', size)
				if len(current.pieces) > 0 {
					current.space = space
					words = append(words, current)
					current = word{}
				} else if last := len(words) - 1; last >= 0 && words[last].space == 0 {
					words[last].space = space
				}
			case !unicode.IsControl(letter):
				current.push(encodeLetter(letter), chosen, size)
			}
		}
	}
	if len(current.pieces) > 0 {
		words = append(words, current)
	}
	return words
}

func wrap(words []word, longest, size float32) [][]word {
	var lines [][]word
	var line []word
	var width float32
	for _, one := range words {
		parts := []word{one}
		if one.width > longest {
			parts = one.split(longest, size)
		}
		for _, part := range parts {
			var gap float32
			if len(line) > 0 {
				gap = line[len(line)-1].space
			}
			if len(line) > 0 && width+gap+part.width > longest {
				lines = append(lines, line)
				line, width = nil, 0
			} else {
				width += gap
			}
			width += part.width
			line = append(line, part)
		}
	}
	if len(line) > 0 || len(lines) == 0 {
		lines = append(lines, line)
	}
	return lines
}
