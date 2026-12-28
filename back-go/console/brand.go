package console

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/organization"
	"aphel/payload"
	"aphel/tenancy"
	"aphel/webapp"
)

const (
	largestLogo        = 1 << 20
	largestForm        = largestLogo + 64<<10
	longestProductName = 40
)

var (
	colorShape = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	logoTypes  = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}
)

type Brand struct {
	ProductName string  `json:"product_name"`
	Color       *string `json:"primary_color"`
	LogoURL     *string `json:"logo_url"`
	CustomName  *string `json:"custom_name"`
}

type brandBody struct {
	ProductName *string `json:"product_name"`
	Color       *string `json:"primary_color"`
}

func (c *Console) shellBrand(ctx context.Context) *webapp.Brand {
	brand, err := c.brand(ctx)
	if err != nil {
		return nil
	}
	meta, err := payload.Encode(brand)
	if err != nil {
		return nil
	}
	shown := &webapp.Brand{Name: "Console " + brand.ProductName, ThemeColor: organization.DefaultColor, Meta: string(meta)}
	if brand.Color != nil {
		shown.ThemeColor = *brand.Color
	}
	if brand.LogoURL != nil {
		shown.Icons = slices.Repeat([]string{*brand.LogoURL}, 3)
	}
	return shown
}

func written(text *string) *string {
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil
	}
	tidy := strings.TrimSpace(*text)
	return &tidy
}

func (b brandBody) check() (name, color *string, err error) {
	var problems fault.Problems
	name, color = written(b.ProductName), written(b.Color)
	if name != nil && utf8.RuneCountInString(*name) > longestProductName {
		problems.Check("product_name", "must have at most 40 characters")
	}
	if color != nil {
		*color = strings.ToLower(*color)
		if !colorShape.MatchString(*color) {
			problems.Check("primary_color", "must be a color like "+organization.DefaultColor)
		}
	}
	return name, color, problems.Failure("invalid console brand")
}

func (c *Console) mountBrand(r *httpapi.Group) {
	show := func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(c.brand(r.Context()))
	}
	r.Open(http.MethodGet, "/brand", show)
	r.Put("/brand", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[brandBody](w, r)
		if err != nil {
			return err
		}
		name, color, err := request.check()
		if err != nil {
			return err
		}
		if err := c.saveBrand(r.Context(), name, color); err != nil {
			return err
		}
		c.audit(r, "console.brand_updated", tenancy.Details{"product_name": name, "primary_color": color})
		return show(w, r)
	})
	r.Open(http.MethodGet, "/brand/logo", c.logo)
	r.Put("/brand/logo", func(w http.ResponseWriter, r *http.Request) error {
		logo, kind, err := readLogo(w, r)
		if err != nil {
			return err
		}
		if err := c.saveLogo(r.Context(), logo, &kind); err != nil {
			return err
		}
		c.audit(r, "console.brand_logo_updated", tenancy.Details{"size": len(logo), "mime_type": kind})
		return show(w, r)
	})
	r.Delete("/brand/logo", func(w http.ResponseWriter, r *http.Request) error {
		if err := c.saveLogo(r.Context(), nil, nil); err != nil {
			return err
		}
		c.audit(r, "console.brand_logo_removed", tenancy.Details{})
		return show(w, r)
	})
}

func (c *Console) logo(w http.ResponseWriter, r *http.Request) error {
	found, err := c.storedLogo(r.Context())
	if err != nil {
		return err
	}
	if found == nil {
		return fault.New(fault.NotFound, "brand_image_not_found", "the console has no logo")
	}
	header := w.Header()
	header.Set("Content-Type", found.kind)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "public, max-age=300")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Content-Length", strconv.Itoa(len(found.content)))
	_, err = w.Write(found.content)
	return err
}

func readLogo(w http.ResponseWriter, r *http.Request) ([]byte, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, largestForm)
	var logo []byte
	found := false
	err := eachPart(r, "send the logo as multipart/form-data", func(name string, content io.Reader) (err error) {
		if name != "logo" {
			return nil
		}
		found = true
		if logo, err = io.ReadAll(content); err != nil {
			return fault.New(fault.Validation, "", "the logo could not be read")
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	refused := func(problem string) error { return fault.Field("invalid logo", "logo", problem) }
	kind := http.DetectContentType(logo)
	switch {
	case !found:
		return nil, "", refused("is required")
	case len(logo) > largestLogo:
		return nil, "", refused("must have at most 1 MB")
	case !slices.Contains(logoTypes, kind):
		return nil, "", refused("must be a PNG, JPEG, WebP or GIF image")
	}
	return logo, kind, nil
}

func eachPart(r *http.Request, malformed string, read func(name string, content io.Reader) error) error {
	parts, err := files.FormParts(r)
	if err != nil {
		return fault.New(fault.Validation, "", malformed)
	}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fault.New(fault.Validation, "", "the form could not be read")
		}
		if err := read(part.FormName(), part); err != nil {
			return err
		}
	}
}
