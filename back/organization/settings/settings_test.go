package settings

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestResizedKeepsColorAndTransparency(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for x := range 200 {
		for y := range 100 {
			source.Set(x, y, color.NRGBA{200, 40, 10, 255})
		}
	}
	var written bytes.Buffer
	if err := png.Encode(&written, source); err != nil {
		t.Fatal(err)
	}
	for _, size := range iconSizes {
		drawn, err := resized(written.Bytes(), size)
		if err != nil {
			t.Fatal(err)
		}
		read, err := png.Decode(bytes.NewReader(drawn))
		if err != nil || read.Bounds().Dx() != size || read.Bounds().Dy() != size {
			t.Fatalf("size %d: %v", size, err)
		}
		if top := color.NRGBAModel.Convert(read.At(size/2, size/4)); top != (color.NRGBA{200, 40, 10, 255}) {
			t.Errorf("size %d: %v", size, top)
		}
		if _, _, _, alpha := read.At(size/2, size-1).RGBA(); alpha != 0 {
			t.Errorf("size %d lost its transparency", size)
		}
	}
	if _, err := resized([]byte("nothing"), 32); err == nil {
		t.Error("an invalid image was accepted")
	}
}

func TestKnownTimezone(t *testing.T) {
	for name, known := range map[string]bool{"America/Sao_Paulo": true, "UTC": true, "": false, "Local": false, "../etc/passwd": false, "Mars/Olympus": false} {
		if knownTimezone(name) != known {
			t.Errorf("%q: known should be %v", name, known)
		}
	}
}
