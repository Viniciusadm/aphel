package reading

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"aphel/field"
	"aphel/module"
	"aphel/payload"
	"aphel/text"
)

const Point = "document_library.recognition"

type Scheme struct {
	Scheme string `json:"scheme"`
	Length int    `json:"length"`
}

type IdentifierRule struct {
	Pattern       string `json:"pattern"`
	Mask          string `json:"mask"`
	Append        string `json:"append,default"`
	Complete      bool   `json:"complete,default"`
	ConfirmWithin *int   `json:"confirm_within"`
	ByRoot        bool   `json:"by_root,default"`
}

type FileNameRule struct {
	Pattern   string `json:"pattern"`
	MinDigits int    `json:"min_digits,default"`
}

type Vocabulary struct {
	Months      []string         `json:"months,default"`
	LongDate    *string          `json:"long_date"`
	Issued      []string         `json:"issued,default"`
	Schemes     []Scheme         `json:"schemes,default"`
	Identifiers []IdentifierRule `json:"identifiers,default"`
	FileName    *FileNameRule    `json:"file_name"`
}

func Load(ctx context.Context) (*Vocabulary, error) {
	contributed, err := module.Contributions(ctx, Point)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(contributed, func(left, right module.Contribution) int { return cmp.Compare(left.Name, right.Name) })
	known := &Vocabulary{}
	for _, contribution := range contributed {
		var added Vocabulary
		if payload.Decode(contribution.Data, &added) == nil {
			known.merge(added)
		}
	}
	return known, nil
}

func (v *Vocabulary) merge(added Vocabulary) {
	if len(v.Months) == 0 {
		v.Months, v.LongDate = added.Months, added.LongDate
	}
	v.Issued = append(v.Issued, added.Issued...)
	v.Schemes = append(v.Schemes, added.Schemes...)
	v.Identifiers = append(v.Identifiers, added.Identifiers...)
	if v.FileName == nil {
		v.FileName = added.FileName
	}
}

func (v *Vocabulary) SchemeOf(identifier string) string {
	for _, known := range v.Schemes {
		if known.Length == len(identifier) {
			return known.Scheme
		}
	}
	return ""
}

func (v *Vocabulary) Identify(written string, byRoot bool) []string {
	found := []string{}
	for index := range v.Identifiers {
		if rule := &v.Identifiers[index]; byRoot || !rule.ByRoot {
			found = rule.apply(written, found)
		}
	}
	return found
}

func (r *IdentifierRule) apply(written string, found []string) []string {
	compiled, err := compile(r.Pattern)
	mask := field.Mask(r.Mask)
	if err != nil || !mask.Known() {
		return found
	}
	for _, place := range compiled.FindAllStringSubmatchIndex(written, -1) {
		var base strings.Builder
		for group := 2; group < len(place); group += 2 {
			if place[group] >= 0 {
				base.WriteString(written[place[group]:place[group+1]])
			}
		}
		base.WriteString(r.Append)
		value, valid := r.value(mask, base.String())
		if valid && r.confirmed(value, base.Len(), written[place[1]:]) && !slices.Contains(found, value) {
			found = append(found, value)
		}
	}
	return found
}

func (r *IdentifierRule) value(mask field.Mask, base string) (string, bool) {
	if !r.Complete {
		return mask.Normalize(base)
	}
	if mask != "cnpj" {
		return "", false
	}
	return field.CompleteCNPJ(base)
}

func (r *IdentifierRule) confirmed(value string, given int, after string) bool {
	if r.ConfirmWithin == nil {
		return true
	}
	digits := ""
	if given <= len(value) {
		digits = value[given:]
	}
	expected, err := compile(`(?:^|\D)` + regexp.QuoteMeta(digits) + `(?:\D|$)`)
	return err == nil && expected.MatchString(text.Cut(after, *r.ConfirmWithin))
}
