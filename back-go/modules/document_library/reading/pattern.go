package reading

import (
	"regexp"
	"strings"
)

const (
	digit     = `\p{Nd}`
	wordClass = `\p{L}\p{M}\p{Nd}\p{Pc}`
	spaces    = `\s\v\x{85}\p{Z}`
)

var classes = map[byte]struct{ alone, within string }{
	'd': {digit, digit}, 'D': {`\P{Nd}`, `\P{Nd}`},
	'w': {"[" + wordClass + "]", wordClass}, 'W': {"[^" + wordClass + "]", ""},
	's': {"[" + spaces + "]", spaces}, 'S': {"[^" + spaces + "]", ""},
}

func Compile(pattern string) (*regexp.Regexp, error) { return compile("(?i)" + pattern) }

func compile(pattern string) (*regexp.Regexp, error) {
	var written strings.Builder
	within := false
	for index := 0; index < len(pattern); index++ {
		letter := pattern[index]
		switch {
		case letter == '\\' && index+1 < len(pattern):
			index++
			class := classes[pattern[index]]
			replaced := class.alone
			if within {
				replaced = class.within
			}
			if replaced == "" {
				replaced = pattern[index-1 : index+1]
			}
			written.WriteString(replaced)
			continue
		case letter == '[' && !within:
			within = true
			if rest := pattern[index+1:]; strings.HasPrefix(rest, "]") || strings.HasPrefix(rest, "^]") {
				end := index + 1 + strings.IndexByte(rest, ']')
				written.WriteString(pattern[index : end+1])
				index = end
				continue
			}
		case letter == ']':
			within = false
		}
		written.WriteByte(letter)
	}
	return regexp.Compile(written.String())
}
