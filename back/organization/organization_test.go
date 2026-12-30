package organization

import (
	"context"
	"encoding/json"
	"testing"
)

func TestTidyAddresses(t *testing.T) {
	for written, tidied := range map[string]string{" HTTPS://Loja.Example.com:8080/ ": "loja.example.com:8080", "bad host": "bad host", "-a.com": "-a.com", "a.com:0": "a.com:0"} {
		if host := TidyHost(written); host != tidied {
			t.Errorf("host %q became %q", written, host)
		}
	}
	for written, tidied := range map[string]string{"App/": "/app", "": "/", "//": "/", "/API": "/API", "a/b": "a/b"} {
		if path := TidyPath(written); path != tidied {
			t.Errorf("path %q became %q", written, path)
		}
	}
	for written, valid := range map[string]bool{"https://a.com/x": true, "http://localhost:1": true, "https://": false, "https://a.com?x": false, "a.com": false} {
		if is(written, tidyBaseURL) != valid {
			t.Errorf("%q: valid should be %v", written, valid)
		}
	}
}

func TestConfigKeepsMembersOfOtherModules(t *testing.T) {
	written := `{"max_upload_mb":7,"site":{"big":12345678901234567890},"mounts":{"app":{"base_path":"/app"}},"storage":{"driver":"local","path":"x"}}`
	config, err := parseConfig(context.Background(), []byte(written))
	if err != nil {
		t.Fatal(err)
	}
	if config.MaxUploadMB != 7 || config.Mounts.App.BasePath != "/app" || config.Mounts.Site.BasePath != "/s" || config.Mail.Port != 587 || len(config.Extensions) != 1 {
		t.Errorf("%+v", config)
	}
	stored, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	var again map[string]json.RawMessage
	if err := json.Unmarshal(stored, &again); err != nil || string(again["site"]) != `{"big":12345678901234567890}` {
		t.Errorf("%s %v", stored, err)
	}
}

func TestSiteAddress(t *testing.T) {
	config := defaults()
	address, host := "https://app.example.com", "www.example.com"
	config.PublicBaseURL = &address
	if config.SiteBaseURL() != "https://app.example.com/s" {
		t.Error(config.SiteBaseURL())
	}
	config.Mounts.Site.Host, config.Mounts.Site.BasePath = &host, "/"
	if config.SiteBaseURL() != "https://www.example.com" {
		t.Error(config.SiteBaseURL())
	}
}
