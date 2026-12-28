package customer_portal

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/portal"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/sitepack"
	"aphel/version"
)

const (
	codeSignIn  = "customer_portal_sign_in_required"
	codeSection = "customer_portal_section_not_found"

	areaTemplate = "site/area.html"
	areaKey      = "area"
	uncached     = "private, no-store"
)

//go:embed site/area.html
var areaSource string

var islands = sitepack.CoreIslands(portal.Key, areaKey)

type area struct{}

func (area) Bundles(context.Context) ([]site.Bundle, error) {
	name := "Área do cliente"
	return []site.Bundle{{
		Owner: portal.Key, Name: &name, Revision: version.Current, Islands: []string{areaKey},
		Pages: []site.Page{{
			Key: areaKey, Path: "/area", Template: areaTemplate, Source: site.Source{Kind: site.Static},
			SEO: site.SEO{NoIndex: true}, RequiresCustomer: true,
		}},
		Templates: []site.Template{{Name: areaTemplate, Source: areaSource}},
		Account:   []site.MenuItem{{Key: areaKey, Label: name, Page: areaKey, Labels: map[string]string{"en": "Customer area"}}},
	}}, nil
}

func (area) Asset(context.Context, string, string) (*site.Asset, error) { return nil, nil }

func (area) Island(ctx context.Context, owner, name string) ([]byte, error) {
	return islands.Island(ctx, owner, name)
}

func signedIn(customer *site.Customer) (string, error) {
	if customer == nil {
		return "", fault.New(fault.Unauthorized, codeSignIn, "entre na sua conta para ver a área do cliente")
	}
	person, valid := "", false
	if customer.PersonID != nil {
		person, valid = clock.ParseID(*customer.PersonID)
	}
	if !valid {
		return "", fault.New(fault.Forbidden, codeNoAccess, "sua conta ainda não tem acesso à área do cliente")
	}
	return person, nil
}

func serve(w http.ResponseWriter, r *http.Request, call *site.Call) (bool, error) {
	if call.Owner != portal.Key {
		return false, nil
	}
	person, err := signedIn(call.Customer)
	if err != nil {
		return true, err
	}
	ctx := access.With(r.Context(), access.System().ActingAs(portal.Key, call.Customer.ID))
	path := strings.Trim(call.Path, "/")
	if path == "me" && r.Method == http.MethodGet {
		shown, err := profile(ctx, call.Customer, person)
		if err != nil {
			return true, err
		}
		return true, answer(w, shown)
	}
	if rest, found := strings.CutPrefix(path, "sections/"); found {
		return true, section(w, r.WithContext(ctx), call, person, rest)
	}
	return true, fault.New(fault.NotFound, codeSection, "rota não encontrada")
}

func answer(w http.ResponseWriter, value any) error {
	w.Header().Set("Cache-Control", uncached)
	return httpapi.JSON(w, http.StatusOK, value)
}

type reachedCompany struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Role     string  `json:"role"`
	Sections []entry `json:"sections"`
}

func profile(ctx context.Context, customer *site.Customer, person string) (any, error) {
	known, err := entries(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := grantsOfPerson(ctx, person)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for index, row := range rows {
		ids[index] = row.CompanyID
	}
	named := partiesOf(ctx, organizations.Record, ids)
	companies := []reachedCompany{}
	for _, row := range rows {
		if company, found := named[row.CompanyID]; found {
			companies = append(companies, reachedCompany{row.CompanyID, company.Name, row.Role, visibleTo(row.Role, known)})
		}
	}
	slices.SortStableFunc(companies, func(left, right reachedCompany) int { return strings.Compare(left.Name, right.Name) })
	slots, err := slotIslands(ctx)
	return map[string]any{
		"customer": map[string]string{"name": customer.Name, "email": customer.Email}, "companies": companies, "slots": slots,
	}, err
}

func nativeSection(ctx context.Context, person, key, written string) (*grant, *portal.Section, error) {
	company, valid := clock.ParseID(written)
	if !valid {
		return nil, nil, fault.New(fault.Forbidden, codeNoAccess, "sem acesso a esta empresa")
	}
	row, err := findPair(ctx, person, company)
	if err != nil {
		return nil, nil, err
	}
	if row == nil {
		return nil, nil, fault.New(fault.Forbidden, codeNoAccess, "sem acesso a esta empresa")
	}
	known, err := entries(ctx)
	if err != nil {
		return nil, nil, err
	}
	at := slices.IndexFunc(known, func(one entry) bool { return one.native != nil && one.Key == key })
	if at < 0 {
		return nil, nil, fault.New(fault.NotFound, codeSection, "seção não encontrada")
	}
	if !known[at].allows(row.Role) {
		return nil, nil, fault.New(fault.Forbidden, codeNoAccess, "seu papel nesta empresa não vê esta seção")
	}
	return row, known[at].native, nil
}

func section(w http.ResponseWriter, r *http.Request, call *site.Call, person, rest string) error {
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) < 2 {
		return fault.New(fault.NotFound, codeSection, "seção não encontrada")
	}
	row, native, err := nativeSection(r.Context(), person, parts[0], parts[1])
	if err != nil {
		return err
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(body) == 0 {
		body = []byte("null")
	}
	if !json.Valid(body) {
		return fault.New(fault.Validation, "", "the body must be JSON")
	}
	asked := &portal.Call{
		CustomerID: call.Customer.ID, PersonID: person, CompanyID: row.CompanyID, Role: row.Role, Method: r.Method,
		Query: plainQuery(r.URL.RawQuery), Body: body, IP: call.Client,
	}
	if len(parts) == 3 {
		asked.Path = parts[2]
	}
	reply, err := native.Handle(r.Context(), asked)
	if err != nil {
		return err
	}
	if file, download := reply.(*portal.File); download {
		return send(w, file)
	}
	return answer(w, reply)
}

func plainQuery(raw string) map[string]string {
	found := map[string]string{}
	for pair := range strings.SplitSeq(raw, "&") {
		if name, value, valued := strings.Cut(pair, "="); valued {
			found[name] = strings.ReplaceAll(value, "+", " ")
		}
	}
	return found
}

func safeName(name string) string {
	return strings.Map(func(letter rune) rune {
		if letter < 0x80 && (letter >= '0' && letter <= '9' || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z') || strings.ContainsRune(".-_ ", letter) {
			return letter
		}
		return -1
	}, name)
}

func send(w http.ResponseWriter, file *portal.File) error {
	header := w.Header()
	header.Set("Content-Type", file.Type)
	header.Set("Content-Disposition", `attachment; filename="`+safeName(file.Name)+`"`)
	header.Set("Cache-Control", uncached)
	_, err := w.Write(file.Content)
	return err
}
