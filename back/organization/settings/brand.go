package settings

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"slices"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"aphel/fault"
	"aphel/files"
	"aphel/organization"
	"aphel/payload"
	"aphel/tenant"
)

const (
	CodeImageNotFound = "brand_image_not_found"

	largestImage = 2 << 20
	smallestIcon = 192
	iconField    = "icon_file_id"
	kernelRadius = 3
)

var (
	imageTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}
	iconSizes  = []int{32, 180, 192, 256, 512}
	lanczos    = draw.Kernel{Support: kernelRadius, At: lanczosAt}
)

func (u *profileUpdate) images(ctx context.Context, next *organization.Profile, problems *fault.Problems) error {
	for _, slot := range []struct {
		field  string
		wanted payload.Optional[string]
		target **string
	}{
		{"logo_file_id", u.Logo, &next.Logo},
		{"logo_dark_file_id", u.LogoDark, &next.LogoDark},
		{iconField, u.Icon, &next.Icon},
		{"login_image_file_id", u.LoginImage, &next.LoginImage},
	} {
		if !slot.wanted.Set {
			continue
		}
		*slot.target = nil
		if slot.wanted.Value == nil {
			continue
		}
		file, problem, err := imageFile(ctx, *slot.wanted.Value, slot.field == iconField)
		if err != nil {
			return err
		}
		if problem != "" {
			problems.Check(slot.field, problem)
			continue
		}
		*slot.target = &file.ID
	}
	return nil
}

func imageFile(ctx context.Context, id string, icon bool) (file *files.File, problem string, err error) {
	file, err = files.Find(ctx, id)
	switch {
	case err != nil:
		return nil, "", err
	case file == nil:
		return nil, "file was not found", nil
	case !slices.Contains(imageTypes, file.Type):
		return nil, "must be a PNG, JPEG, WebP or GIF image", nil
	case file.Size > largestImage:
		return nil, fmt.Sprintf("must have at most %d bytes", largestImage), nil
	case !icon:
		return file, "", nil
	}
	content, err := imageContent(ctx, file)
	if err != nil {
		return nil, "", err
	}
	measured, _, unreadable := image.DecodeConfig(bytes.NewReader(content))
	if unreadable != nil || measured.Width != measured.Height || measured.Width < smallestIcon {
		return nil, fmt.Sprintf("must be a square image of at least %d pixels", smallestIcon), nil
	}
	return file, "", nil
}

func imageContent(ctx context.Context, file *files.File) ([]byte, error) {
	stored, err := file.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer stored.Close()
	content, err := io.ReadAll(io.LimitReader(stored, largestImage+1))
	if err != nil {
		return nil, fault.Wrap(err, "could not read a brand image")
	}
	if len(content) > largestImage {
		return nil, fault.New(fault.Internal, "", "brand image is larger than allowed")
	}
	return content, nil
}

func noImage() error {
	return fault.New(fault.NotFound, CodeImageNotFound, "the organization has no such brand image")
}

func brandFile(ctx context.Context, id *string) (*files.File, error) {
	if id == nil {
		return nil, noImage()
	}
	file, err := files.Find(ctx, *id)
	if err == nil && file == nil {
		return nil, noImage()
	}
	return file, err
}

func brandImage(w http.ResponseWriter, r *http.Request) error {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		return err
	}
	profile := &config.Profile
	chosen, known := map[string]*string{
		"logo":        profile.Logo,
		"logo-dark":   profile.LogoDark,
		"icon":        profile.Icon,
		"login-image": profile.LoginImage,
	}[r.PathValue("image")]
	if !known {
		return fault.New(fault.NotFound, CodeImageNotFound, "no such brand image")
	}
	file, err := brandFile(r.Context(), chosen)
	if err != nil {
		return err
	}
	content, err := file.Open(r.Context())
	if err != nil {
		return err
	}
	defer content.Close()
	sendImage(w, r, file.Type, file.Size, content)
	return nil
}

func sendImage(w http.ResponseWriter, r *http.Request, kind string, size int64, content io.Reader) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	files.Stream(w, r, kind, size, content)
}

type drawnIcons struct {
	mutex sync.Mutex
	file  string
	drawn map[int][]byte
}

var icons = tenant.NewLocal(func() *drawnIcons { return &drawnIcons{} })

func icon(ctx context.Context, size int) ([]byte, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(iconSizes, size) || config.Profile.Icon == nil {
		return nil, noImage()
	}
	kept, err := icons.In(ctx)
	if err != nil {
		return nil, err
	}
	kept.mutex.Lock()
	defer kept.mutex.Unlock()
	if kept.file != *config.Profile.Icon {
		kept.file, kept.drawn = *config.Profile.Icon, map[int][]byte{}
	}
	if drawn := kept.drawn[size]; drawn != nil {
		return drawn, nil
	}
	file, err := brandFile(ctx, config.Profile.Icon)
	if err != nil {
		return nil, err
	}
	content, err := imageContent(ctx, file)
	if err != nil {
		return nil, err
	}
	kept.drawn[size], err = resized(content, size)
	return kept.drawn[size], err
}

func resized(content []byte, size int) ([]byte, error) {
	source, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, fault.Wrap(err, "cannot decode the icon")
	}
	target := image.NewNRGBA(image.Rect(0, 0, size, size))
	lanczos.Scale(target, target.Bounds(), source, source.Bounds(), draw.Src, nil)
	var written bytes.Buffer
	if err := png.Encode(&written, target); err != nil {
		return nil, fault.Wrap(err, "cannot encode the icon")
	}
	return written.Bytes(), nil
}

func lanczosAt(distance float64) float64 {
	if distance == 0 {
		return 1
	}
	angle := math.Pi * distance
	return kernelRadius * math.Sin(angle) * math.Sin(angle/kernelRadius) / (angle * angle)
}
