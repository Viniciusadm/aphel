package organization

import (
	"context"

	"github.com/google/uuid"

	"aphel/change"
	"aphel/database"
	"aphel/tenant"
)

const (
	DefaultColor   = "#4f46e5"
	defaultProduct = "Aphel"

	profileColumns = "name, logo_file_id, logo_dark_file_id, icon_file_id, login_image_file_id, branding, primary_color, locale, timezone, currency"
)

type Texts struct {
	ProductName    *string `json:"product_name"`
	ShortName      *string `json:"short_name"`
	LoginTagline   *string `json:"login_tagline"`
	LoginSubline   *string `json:"login_subline"`
	EmailSignature *string `json:"email_signature"`
	HidePoweredBy  bool    `json:"hide_powered_by,default"`
	HideDocs       bool    `json:"hide_docs,default"`
}

type Brand struct {
	ProductName      string  `json:"product_name"`
	ShortName        string  `json:"short_name"`
	OrganizationName string  `json:"organization_name"`
	PrimaryColor     *string `json:"primary_color"`
	LoginTagline     *string `json:"login_tagline"`
	LoginSubline     *string `json:"login_subline"`
	ShowPoweredBy    bool    `json:"show_powered_by"`
	ShowDocs         bool    `json:"show_docs"`
	LogoURL          *string `json:"logo_url"`
	LogoDarkURL      *string `json:"logo_dark_url"`
	IconURL          *string `json:"icon_url"`
	LoginImageURL    *string `json:"login_image_url"`
	Custom           bool    `json:"custom"`
}

type Profile struct {
	Name         string  `json:"name"`
	Logo         *string `json:"logo_file_id"`
	LogoDark     *string `json:"logo_dark_file_id"`
	Icon         *string `json:"icon_file_id"`
	LoginImage   *string `json:"login_image_file_id"`
	PrimaryColor *string `json:"primary_color"`
	Locale       string  `json:"locale"`
	Timezone     string  `json:"timezone"`
	Currency     string  `json:"currency"`
	Texts        Texts   `json:"branding"`
	Brand        Brand   `json:"brand"`
}

func Find(ctx context.Context) (*Profile, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found Profile, err error) {
		return found, found.scan(row)
	}, "SELECT "+profileColumns+" FROM organization_settings WHERE id = 1")
}

func (p *Profile) scan(row database.Row, more ...any) error {
	var texts database.Stored[Texts]
	targets := []any{&p.Name, &p.Logo, &p.LogoDark, &p.Icon, &p.LoginImage, &texts, &p.PrimaryColor, &p.Locale, &p.Timezone, &p.Currency}
	err := row.Scan(append(targets, more...)...)
	p.Texts = texts.Value
	p.Brand = p.brand()
	return err
}

func (p *Profile) ProductName() string {
	if p.Texts.ProductName == nil {
		return defaultProduct
	}
	return *p.Texts.ProductName
}

func (p *Profile) brand() Brand {
	product := p.ProductName()
	short := product
	if p.Texts.ShortName != nil {
		short = *p.Texts.ShortName
	}
	return Brand{
		ProductName:      product,
		ShortName:        short,
		OrganizationName: p.Name,
		PrimaryColor:     p.PrimaryColor,
		LoginTagline:     p.Texts.LoginTagline,
		LoginSubline:     p.Texts.LoginSubline,
		ShowPoweredBy:    !p.Texts.HidePoweredBy,
		ShowDocs:         !p.Texts.HideDocs,
		LogoURL:          ImagePath("logo", p.Logo),
		LogoDarkURL:      ImagePath("logo-dark", p.LogoDark),
		IconURL:          ImagePath("icon", p.Icon),
		LoginImageURL:    ImagePath("login-image", p.LoginImage),
		Custom:           product != defaultProduct,
	}
}

func ImagePath(slug string, file *string) *string {
	if file == nil {
		return nil
	}
	path := "/api/v1/public/brand/" + slug + "?v=" + *file
	return &path
}

func Ref() *change.Ref { return &change.Ref{Type: "organization", ID: uuid.Nil.String()} }
