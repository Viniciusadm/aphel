package main

import (
	"fmt"
	"go/scanner"
	"go/token"
	"hash/maphash"
)

type word struct {
	text string
	line int
}

type place struct{ source, at int }

func words(one *source) []word {
	var found []word
	var reader scanner.Scanner
	places := token.NewFileSet()
	file := places.AddFile(one.path, places.Base(), len(one.text))
	reader.Init(file, one.text, nil, 0)
	importing := false
	for {
		at, kind, text := reader.Scan()
		switch {
		case kind == token.EOF:
			return found
		case kind == token.IMPORT:
			importing = true
			continue
		case importing && (kind == token.FUNC || kind == token.TYPE || kind == token.VAR || kind == token.CONST):
			importing = false
		}
		if importing {
			continue
		}
		if text == "" || !kind.IsLiteral() {
			text = kind.String()
		}
		found = append(found, word{text, file.Line(at)})
	}
}

func copies(sources []*source, shortest int) []string {
	seed := maphash.MakeSeed()
	content := make([][]word, len(sources))
	seen := map[uint64]place{}
	var problems []string
	for index, one := range sources {
		content[index] = words(one)
		mine := content[index]
		for at := 0; at+shortest <= len(mine); at++ {
			key := digest(seed, mine[at:at+shortest])
			first, known := seen[key]
			if !known {
				seen[key] = place{index, at}
				continue
			}
			if first.source == index && first.at+shortest > at {
				continue
			}
			length := common(content[first.source][first.at:], mine[at:])
			if length < shortest {
				continue
			}
			other := content[first.source]
			problems = append(problems, fmt.Sprintf("%s:%d: %d words repeat %s:%d", one.path, mine[at].line, length, sources[first.source].path, other[first.at].line))
			at += length - 1
		}
	}
	return problems
}

func digest(seed maphash.Seed, window []word) uint64 {
	var hash maphash.Hash
	hash.SetSeed(seed)
	for _, one := range window {
		hash.WriteString(one.text)
		hash.WriteByte(0)
	}
	return hash.Sum64()
}

func common(left, right []word) int {
	length := 0
	for length < len(left) && length < len(right) && left[length].text == right[length].text {
		length++
	}
	return length
}
