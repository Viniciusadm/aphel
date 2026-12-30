package reading

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/text"
)

const longestExtension = 5

type Named struct {
	Kind       *Kind
	Extra      string
	Identifier string
}

func (v *Vocabulary) FromName(kinds []Kind, file string) *Named {
	stem := file
	if dot := strings.LastIndexByte(file, '.'); dot >= 0 {
		stem = file[:dot]
	}
	rest, identifier := v.trailing(strings.ToLower(strings.TrimSpace(stem)))
	rest = strings.TrimRight(rest, "_-. ")
	var candidates []*Kind
	for index := range kinds {
		if kinds[index].Active {
			candidates = append(candidates, &kinds[index])
		}
	}
	slices.SortStableFunc(candidates, func(left, right *Kind) int { return cmp.Compare(len(right.Key), len(left.Key)) })
	for _, kind := range candidates {
		key := strings.ToLower(kind.Key)
		if rest == key {
			return &Named{Kind: kind, Identifier: identifier}
		}
		if extra, found := strings.CutPrefix(rest, key+"_"); found && extra != "" {
			return &Named{kind, extra, identifier}
		}
	}
	return nil
}

func (v *Vocabulary) trailing(stem string) (rest, identifier string) {
	if v.FileName == nil {
		return stem, ""
	}
	compiled, err := compile(v.FileName.Pattern)
	if err != nil {
		return stem, ""
	}
	place := compiled.FindStringSubmatchIndex(stem)
	if len(place) < 4 || place[2] < 0 {
		return stem, ""
	}
	found := stem[place[2]:place[3]]
	if len(text.Digits(found)) < v.FileName.MinDigits {
		return stem, ""
	}
	return stem[:place[0]], strings.ToUpper(found)
}

func (v *Vocabulary) FromExtra(kind *Kind, extra string, today clock.Day) Detected {
	found := Detected{IssuedOn: &today}
	numeric := text.Digits(extra) == extra
	switch {
	case extra == "":
	case numeric && len(extra) == 6:
		found.Period = v.period(extra)
	case numeric && len(extra) == 4:
		year, _ := strconv.Atoi(extra)
		read := int32(year)
		found.Year = &read
	default:
		found.Identifier = &extra
	}
	if kind.Validity == FixedDays {
		kind.Expire(&found)
	}
	return found
}

func WithExtension(name, file string) string {
	if at := strings.LastIndexByte(name, '.'); at >= 0 && len(name)-at-1 >= 1 && len(name)-at-1 <= longestExtension {
		return name
	}
	at := strings.LastIndexByte(file, '.')
	if at < 0 || at == len(file)-1 || len(file)-at-1 > longestExtension {
		return name
	}
	return name + strings.ToLower(file[at:])
}
