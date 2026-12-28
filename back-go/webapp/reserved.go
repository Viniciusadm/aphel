package webapp

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"aphel/organization"
	"aphel/payload"
)

const (
	docsPath  = "docs"
	llmsIndex = "llms.txt"
	llmsFull  = "llms-full.txt"
)

var manifestIcons = []int{192, 512}

type manifestIcon struct {
	Source  string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

func isDocs(name string) bool { return name == docsPath || strings.HasPrefix(name, docsPath+"/") }

func serveReserved(w http.ResponseWriter, name, appPrefix string, profile *organization.Profile) {
	hidden := profile != nil && profile.Texts.HideDocs
	switch {
	case hidden && (isDocs(name) || name == llmsIndex || name == llmsFull):
		w.WriteHeader(http.StatusNotFound)
		return
	case name == manifestFile:
		manifest(w, appPrefix, profile)
		return
	}
	requested := name
	if name == llmsIndex || name == llmsFull {
		requested = docsPath + "/" + name
	}
	if sendFile(w, requested, http.StatusOK) {
		return
	}
	if isDocs(name) && (sendFile(w, strings.TrimRight(name, "/")+"/"+indexFile, http.StatusOK) || sendFile(w, notFoundDocs, http.StatusNotFound)) {
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func manifest(w http.ResponseWriter, appPrefix string, profile *organization.Profile) {
	written, err := fs.ReadFile(assets(), manifestFile)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var fields map[string]any
	if err := json.Unmarshal(written, &fields); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	for _, field := range []string{"id", "start_url", "scope"} {
		fields[field] = appPrefix + "/"
	}
	if profile != nil {
		brandManifest(fields, profile)
	}
	content, err := payload.Encode(fields)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	send(w, typeOf(manifestFile), string(content))
}

func brandManifest(fields map[string]any, profile *organization.Profile) {
	fields["name"], fields["description"] = profile.Brand.ProductName, profile.Brand.ProductName
	fields["short_name"], fields["theme_color"] = profile.Brand.ShortName, profile.ThemeColor()
	if profile.Icon == nil {
		return
	}
	icons := make([]manifestIcon, len(manifestIcons))
	for index, size := range manifestIcons {
		text := strconv.Itoa(size)
		icons[index] = manifestIcon{*iconPath(profile, size), text + "x" + text, "image/png", "any"}
	}
	fields["icons"] = icons
}

func iconPath(profile *organization.Profile, size int) *string {
	return organization.ImagePath("icon/"+strconv.Itoa(size), profile.Icon)
}
