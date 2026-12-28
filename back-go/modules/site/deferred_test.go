package site

import (
	"encoding/base64"
	"strings"
	"testing"

	"aphel/payload"

	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

func TestListsAndEmbedsSurviveTheirMarker(t *testing.T) {
	list, err := siteList(nil, []value.Value{value.FromString("blog"), value.FromString("author")}, named{})
	if err != nil {
		t.Fatal(err)
	}
	embed, err := embedded(nil, []value.Value{value.FromString("form"), value.FromString("contact")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for kind, marker := range map[string]value.Value{deferredList: list, deferredEmbed: embed} {
		html, _ := marker.AsString()
		encoded := strings.TrimSuffix(strings.TrimPrefix(html, markerStart), markerEnd)
		written, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		var read deferred
		if err := payload.Decode(written, &read); err != nil || read.Kind != kind {
			t.Errorf("%s: read %+v, error %v, from %s", kind, read, err, written)
		}
	}
}
