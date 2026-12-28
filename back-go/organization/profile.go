package organization

import (
	"context"

	"aphel/database"
	"aphel/tenant"
)

const defaultProduct = "Aphel"

type Texts struct {
	ProductName    *string `json:"product_name"`
	ShortName      *string `json:"short_name"`
	LoginTagline   *string `json:"login_tagline"`
	LoginSubline   *string `json:"login_subline"`
	EmailSignature *string `json:"email_signature"`
	HidePoweredBy  bool    `json:"hide_powered_by"`
	HideDocs       bool    `json:"hide_docs"`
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
	return database.First(ctx, db, scanProfile, "SELECT name, logo_file_id, logo_dark_file_id, icon_file_id, login_image_file_id, "+
		"branding, primary_color, locale, timezone, currency FROM organization_settings WHERE id = 1")
}

func scanProfile(row database.Row) (Profile, error) {
	var found Profile
	var texts database.Stored[Texts]
	err := row.Scan(&found.Name, &found.Logo, &found.LogoDark, &found.Icon, &found.LoginImage,
		&texts, &found.PrimaryColor, &found.Locale, &found.Timezone, &found.Currency)
	found.Texts = texts.Value
	found.Brand = found.brand()
	return found, err
}

func (p *Profile) brand() Brand {
	product := defaultProduct
	if p.Texts.ProductName != nil {
		product = *p.Texts.ProductName
	}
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
		LogoURL:          image("logo", p.Logo),
		LogoDarkURL:      image("logo-dark", p.LogoDark),
		IconURL:          image("icon", p.Icon),
		LoginImageURL:    image("login-image", p.LoginImage),
		Custom:           product != defaultProduct,
	}
}

func image(slug string, file *string) *string {
	if file == nil {
		return nil
	}
	path := "/api/v1/public/brand/" + slug + "?v=" + *file
	return &path
}
