package duplicates

import (
	"bytes"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/field"
	"aphel/party"
	"aphel/record"
	"aphel/text"
)

const (
	nobody       = "00000000-0000-0000-0000-000000000000"
	shortestCall = 8
	windowSize   = 25
)

func normalizedName(name string) string { return text.NormalizeName(name) }

type fingerprint struct {
	id, name, email, company, domain string
	phones, identifiers              []string
}

func sameText(left, right string) bool { return left != "" && left == right }

func lowered(written string) string { return strings.ToLower(strings.TrimSpace(written)) }

func calls(phones []string) []string {
	var found []string
	for _, phone := range phones {
		if digits := text.Digits(phone); len(digits) >= shortestCall {
			found = append(found, digits)
		}
	}
	return found
}

func shares(left, right []string) bool {
	return slices.ContainsFunc(left, func(one string) bool { return slices.Contains(right, one) })
}

func host(domain string) string {
	domain = strings.TrimSpace(domain)
	for strings.HasPrefix(domain, "www.") {
		domain = domain[4:]
	}
	return strings.ToLower(domain)
}

func (k *kind) matched(left, right *fingerprint, rules []rule) []rule {
	found := []rule{}
	for _, one := range rules {
		matches := false
		switch one {
		case byEmail:
			matches = sameText(lowered(left.email), lowered(right.email))
		case byPhone:
			matches = shares(calls(left.phones), calls(right.phones))
		case byNameAndFirm:
			matches = sameText(left.company, right.company) && similar(k.comparable(left.name), k.comparable(right.name))
		case byDomain:
			matches = sameText(host(left.domain), host(right.domain))
		case byName:
			matches = similar(k.comparable(left.name), k.comparable(right.name))
		case byIdentifier:
			matches = shares(left.identifiers, right.identifiers)
		}
		if matches {
			found = append(found, one)
		}
	}
	return found
}

type keyKind int

const (
	plainColumns keyKind = iota
	loweredColumns
	firmAndName
	wholeTitle
)

type pass struct {
	key     keyKind
	columns []string
}

func (p *pass) group(key []byte) []byte {
	switch p.key {
	case firmAndName:
		group, _, _ := bytes.Cut(key, []byte("|"))
		return group
	case wholeTitle:
		return []byte{}
	}
	return key
}

func (k *kind) passes(rules []rule) []pass {
	var found []pass
	for _, one := range rules {
		switch one {
		case byEmail:
			found = append(found, pass{loweredColumns, []string{"email"}})
		case byPhone:
			found = append(found, pass{plainColumns, k.phoneColumns()})
		case byDomain:
			found = append(found, pass{loweredColumns, []string{"domain"}})
		case byNameAndFirm:
			found = append(found, pass{key: firmAndName})
		case byName:
			found = append(found, pass{key: wholeTitle})
		case byIdentifier:
			for _, alias := range k.identifiers() {
				key := loweredColumns
				if alias.As == record.Exact {
					key = plainColumns
				}
				found = append(found, pass{key, []string{alias.Column}})
			}
		}
	}
	return found
}

type pair struct{ record, duplicate string }

func ordered(left, right string) pair {
	if left <= right {
		return pair{left, right}
	}
	return pair{right, left}
}

type match struct {
	pair
	rules []rule
}

type window struct {
	kind    *kind
	rules   []rule
	pass    *pass
	started bool
	group   []byte
	anchor  *fingerprint
	recent  []*fingerprint
}

func (w *window) push(key []byte, added *fingerprint) []match {
	if group := w.pass.group(key); !w.started || !bytes.Equal(w.group, group) {
		w.started, w.group, w.anchor, w.recent = true, bytes.Clone(group), nil, nil
	}
	var found []match
	compared := []string{added.id}
	compare := func(other *fingerprint) {
		if slices.Contains(compared, other.id) {
			return
		}
		compared = append(compared, other.id)
		if matched := w.kind.matched(other, added, w.rules); len(matched) > 0 {
			found = append(found, match{ordered(other.id, added.id), matched})
		}
	}
	if w.anchor != nil {
		compare(w.anchor)
	}
	for _, other := range w.recent {
		compare(other)
	}
	if w.pass.key != wholeTitle && w.anchor == nil {
		w.anchor = added
		return found
	}
	if len(w.recent) == windowSize {
		w.recent = w.recent[1:]
	}
	w.recent = append(w.recent, added)
	return found
}

type probe struct {
	RecordType string            `json:"record_type"`
	Excluded   *string           `json:"exclude_id"`
	Name       *string           `json:"name"`
	FirstName  *string           `json:"first_name"`
	LastName   *string           `json:"last_name"`
	Email      *string           `json:"email"`
	Phone      *string           `json:"phone"`
	Mobile     *string           `json:"mobile"`
	CompanyID  *string           `json:"company_id"`
	Domain     *string           `json:"domain"`
	Website    *string           `json:"website"`
	Values     map[string]string `json:"values,default"`
}

func trimmed(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func (p *probe) title(k *kind) string {
	if k.family == contact {
		if joined := strings.TrimSpace(trimmed(p.FirstName) + " " + trimmed(p.LastName)); joined != "" {
			return joined
		}
	}
	if name := trimmed(p.Name); name != "" {
		return name
	}
	return strings.TrimSpace(p.Values[k.Title])
}

func (p *probe) fingerprint(k *kind) *fingerprint {
	found := &fingerprint{id: nobody, name: p.title(k)}
	if id, valid := clock.ParseID(trimmed(p.Excluded)); valid {
		found.id = id
	}
	if email, err := field.NormalizeEmail(trimmed(p.Email)); err == nil {
		found.email = email
	}
	for _, written := range []*string{p.Phone, p.Mobile} {
		if written == nil {
			continue
		}
		if phone, err := field.NormalizePhone(*written, "BR"); err == nil {
			found.phones = append(found.phones, phone)
		}
	}
	if id, valid := clock.ParseID(trimmed(p.CompanyID)); valid {
		found.company = id
	}
	if k.family == company {
		if found.domain = party.NormalizeDomain(trimmed(p.Domain)); found.domain == "" {
			found.domain = party.NormalizeDomain(trimmed(p.Website))
		}
	}
	for _, alias := range k.identifiers() {
		written, given := "", false
		if known := k.stored(alias.Column); known != nil {
			written, given = p.Values[known.Key]
		}
		if !given {
			written = p.Values[alias.Column]
		}
		if value := normalizeIdentifier(written, alias.As); value != "" {
			found.identifiers = append(found.identifiers, alias.Column+":"+value)
		}
	}
	return found
}
