package site

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/organization"
	"aphel/query"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	filesSegment  = "files"
	original      = "original"
	mostImages    = 100
	largestSource = 20 << 20
	mostPixels    = 8_000
	jpegQuality   = 82
	webpType      = "image/webp"
)

var publicImages = []string{"image/jpeg", "image/png", webpType, "image/gif"}

func attachedImages(ctx context.Context, kind string, ids ...string) (map[string][]files.File, error) {
	attached, err := files.AttachedTo(ctx, kind, ids)
	for id, found := range attached {
		found = found[:min(len(found), mostImages)]
		attached[id] = slices.DeleteFunc(found, func(file files.File) bool { return !slices.Contains(publicImages, file.Type) })
	}
	return attached, err
}

func imagesOf(ctx context.Context, kind string, ids ...string) (map[string][]any, error) {
	known := slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		_, valid := clock.ParseID(id)
		return !valid
	})
	attached, err := attachedImages(ctx, kind, known...)
	if err != nil {
		return nil, err
	}
	shown := make(map[string][]any, len(ids))
	for _, id := range ids {
		shown[id] = []any{}
		for _, file := range attached[id] {
			shown[id] = append(shown[id], object{
				"id": file.ID, "name": file.Name, "type": file.Type,
				"url": strings.Join([]string{publicBase, filesSegment, kind, id, file.ID, original}, "/"),
			})
		}
	}
	return shown, nil
}

func attachImages(ctx context.Context, exposure *site.Exposure, found []object) error {
	if !exposure.Images || len(found) == 0 {
		return nil
	}
	ids := make([]string, len(found))
	for index, record := range found {
		ids[index] = textAt(record, "id")
	}
	images, err := imagesOf(ctx, exposure.Entity, ids...)
	if err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	var pictures []string
	if entity, err := registry.Require(exposure.Entity); err == nil {
		for _, key := range exposure.Fields {
			if field := entity.Field(key); field != nil && field.Type.IsFile() {
				pictures = append(pictures, key)
			}
		}
	}
	for index, record := range found {
		for _, key := range pictures {
			record[key+"_image"] = nil
			for _, picture := range images[ids[index]] {
				if chosen := textAt(record, key); chosen != "" && textAt(picture, "id") == chosen {
					record[key+"_image"] = picture
				}
			}
		}
		record["images"] = images[ids[index]]
	}
	return nil
}

func holds(record object, field string, expected any) bool {
	actual, present := record[field]
	if !present {
		actual, present = at(record, customFields, field), true
	}
	expectedText, isText := expected.(string)
	written, err := plain(expected)
	if err != nil {
		return false
	}
	if fmt.Sprint(actual) == fmt.Sprint(written) && present {
		return true
	}
	return isText && actual != nil && fmt.Sprint(parsed(expectedText)) == fmt.Sprint(actual)
}

func recordPublished(ctx context.Context, exposure *site.Exposure, id string) (bool, error) {
	ctx = asSite(ctx)
	row, err := firstRecord(ctx, exposure.Entity, query.Where("id", query.Eq, id))
	if err != nil || row == nil || row["archived_at"] != nil {
		return false, err
	}
	for field, expected := range exposure.Conditions {
		if !holds(row, field, expected) {
			return false, nil
		}
	}
	return true, nil
}

func widthOf(variant string) (width int, valid bool) {
	if variant == original {
		return 0, true
	}
	written, sized := strings.CutPrefix(variant, "w")
	width, err := strconv.Atoi(written)
	return width, sized && err == nil && slices.Contains(site.ImageWidths, width)
}

func (s *siteRuntime) serveImage(w http.ResponseWriter, r *http.Request) (bool, error) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 5 || parts[0] != filesSegment {
		return false, nil
	}
	kind, caching := parts[1], daily
	record, validRecord := clock.ParseID(parts[2])
	file, validFile := clock.ParseID(parts[3])
	width, validWidth := widthOf(parts[4])
	if !validRecord || !validFile || !validWidth {
		return false, nil
	}
	ctx := r.Context()
	if kind == site.DesignEntity {
		if shown, err := designPublished(ctx, record); err != nil || !shown {
			return false, err
		}
	} else {
		exposure := s.imageExposure(kind)
		if exposure == nil {
			return false, nil
		}
		shown, err := recordPublished(ctx, exposure, record)
		if err != nil {
			return false, err
		}
		if !shown {
			if preview := activePreview(r); preview == nil || !preview.showsRecord(kind, parts[2]) {
				return false, nil
			}
			caching = privateAnswer
		}
	}
	attached, err := attachedImages(asSite(ctx), kind, record)
	if err != nil {
		return false, err
	}
	index := slices.IndexFunc(attached[record], func(known files.File) bool { return known.ID == file })
	if index < 0 {
		return false, nil
	}
	return true, sendImage(w, r, &attached[record][index], width, parts[4], caching)
}

func sendImage(w http.ResponseWriter, r *http.Request, file *files.File, width int, variant, caching string) error {
	etag := `"` + file.Checksum[:min(len(file.Checksum), 24)] + "-" + variant + `"`
	header := w.Header()
	send := func(kind string, content io.Reader) error {
		header.Set("Content-Type", kind)
		header.Set("ETag", etag)
		header.Set("Cache-Control", caching)
		header.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, err := io.Copy(w, content)
		return err
	}
	if matchesTag(r, etag) {
		header.Set("ETag", etag)
		header.Set("Cache-Control", caching)
		header.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	if width == 0 {
		content, err := file.Open(r.Context())
		if err != nil {
			return err
		}
		defer content.Close()
		return send(file.Type, content)
	}
	kind, content, err := resized(r.Context(), file, width)
	if err != nil {
		return err
	}
	return send(kind, bytes.NewReader(content))
}

func matchesTag(r *http.Request, etag string) bool {
	return slices.ContainsFunc(strings.Split(r.Header.Get("If-None-Match"), ","), func(candidate string) bool {
		return strings.TrimSpace(candidate) == etag
	})
}

func readSource(content io.ReadCloser) ([]byte, error) {
	defer content.Close()
	read, err := io.ReadAll(io.LimitReader(content, largestSource+1))
	if err == nil && len(read) > largestSource {
		err = fault.New(fault.Validation, "site_image_too_large", "the image is too large to resize")
	}
	return read, err
}

func resized(ctx context.Context, file *files.File, width int) (string, []byte, error) {
	kind := "image/png"
	if file.Type == "image/jpeg" || file.Type == webpType {
		kind = file.Type
	}
	kept, err := organization.Storage(ctx)
	if err != nil {
		return "", nil, err
	}
	key := fmt.Sprintf("site/variants/%s/w%d", file.ID, width)
	if stored, err := kept.Open(ctx, key); err == nil {
		if content, err := readSource(stored); err == nil && len(content) > 0 {
			return http.DetectContentType(content), content, nil
		}
	}
	opened, err := kept.Open(ctx, file.StorageKey)
	if err != nil {
		return "", nil, err
	}
	source, err := readSource(opened)
	if err != nil {
		return "", nil, err
	}
	content, err := resize(source, width, kind)
	if err != nil {
		return "", nil, err
	}
	return kind, content, kept.Put(ctx, key, bytes.NewReader(content), int64(len(content)))
}

func unreadable(err error) error {
	return fault.New(fault.Validation, "site_image_invalid", "the image cannot be read: "+err.Error())
}

func resize(source []byte, width int, kind string) ([]byte, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		return nil, unreadable(err)
	}
	if size.Width > mostPixels || size.Height > mostPixels {
		return nil, unreadable(fmt.Errorf("the image is larger than %d pixels", mostPixels))
	}
	picture, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		return nil, unreadable(err)
	}
	if size.Width > width {
		height := max(1, (size.Height*width+size.Width/2)/size.Width)
		scaled := image.NewNRGBA(image.Rect(0, 0, width, height))
		lanczos.Scale(scaled, scaled.Bounds(), picture, picture.Bounds(), draw.Src, nil)
		picture = scaled
	}
	var output bytes.Buffer
	switch kind {
	case "image/jpeg":
		err = jpeg.Encode(&output, picture, &jpeg.Options{Quality: jpegQuality})
	case webpType:
		err = nativewebp.Encode(&output, picture, nil)
	default:
		err = png.Encode(&output, picture)
	}
	return output.Bytes(), err
}
