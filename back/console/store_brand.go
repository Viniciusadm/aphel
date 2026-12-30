package console

import (
	"context"
	"strconv"

	"aphel/clock"
	"aphel/database"
	"aphel/organization"
)

type image struct {
	content []byte
	kind    string
}

func (c *Console) brand(ctx context.Context) (*Brand, error) {
	found, err := database.First(ctx, c.Control.DB, func(row database.Row) (Brand, error) {
		brand := Brand{ProductName: organization.DefaultProduct}
		var kind *string
		var updated clock.Moment
		err := row.Scan(&brand.CustomName, &brand.Color, &kind, &updated)
		if brand.CustomName != nil {
			brand.ProductName = *brand.CustomName
		}
		if kind != nil {
			address := prefix + "/brand/logo?v=" + strconv.FormatInt(updated.UnixMicro(), 10)
			brand.LogoURL = &address
		}
		return brand, err
	}, "SELECT product_name, primary_color, logo_mime, updated_at FROM console_settings WHERE id = 1")
	if err == nil && found == nil {
		found = &Brand{ProductName: organization.DefaultProduct}
	}
	return found, err
}

func (c *Console) saveBrand(ctx context.Context, name, color *string) error {
	_, err := database.Exec(ctx, c.Control.DB, "INSERT INTO console_settings (id, product_name, primary_color) VALUES (1, ?, ?)"+
		" ON DUPLICATE KEY UPDATE product_name = VALUES(product_name), primary_color = VALUES(primary_color)", name, color)
	return err
}

func (c *Console) saveLogo(ctx context.Context, logo []byte, kind *string) error {
	_, err := database.Exec(ctx, c.Control.DB, "INSERT INTO console_settings (id, logo, logo_mime) VALUES (1, ?, ?)"+
		" ON DUPLICATE KEY UPDATE logo = VALUES(logo), logo_mime = VALUES(logo_mime)", logo, kind)
	return err
}

func (c *Console) storedLogo(ctx context.Context) (*image, error) {
	return database.First(ctx, c.Control.DB, func(row database.Row) (one image, err error) {
		return one, row.Scan(&one.content, &one.kind)
	}, "SELECT logo, logo_mime FROM console_settings WHERE id = 1 AND logo IS NOT NULL AND logo_mime IS NOT NULL")
}
