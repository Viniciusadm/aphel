package identity

import (
	"fmt"
	"net/netip"
	"strings"
)

type Device struct {
	Browser string
	System  string
	Kind    string
}

type marker struct{ found, name string }

var (
	browsers = []marker{
		{"Edg/", "Edge"}, {"EdgA/", "Edge"}, {"EdgiOS/", "Edge"}, {"Edge/", "Edge"},
		{"OPR/", "Opera"}, {"Opera", "Opera"}, {"SamsungBrowser/", "Samsung Internet"},
		{"YaBrowser/", "Yandex"}, {"Vivaldi/", "Vivaldi"}, {"FxiOS/", "Firefox"},
		{"Firefox/", "Firefox"}, {"CriOS/", "Chrome"}, {"Chromium/", "Chromium"},
		{"Chrome/", "Chrome"}, {"Safari/", "Safari"}, {"curl/", "curl"},
		{"PostmanRuntime/", "Postman"}, {"python-requests/", "Python"}, {"okhttp/", "OkHttp"},
	}
	systems = []marker{
		{"Windows", "Windows"}, {"iPhone", "iOS"}, {"iPad", "iPadOS"}, {"iPod", "iOS"},
		{"Android", "Android"}, {"CrOS", "ChromeOS"}, {"Macintosh", "macOS"},
		{"Mac OS X", "macOS"}, {"Linux", "Linux"},
	}
	robots  = []string{"bot", "crawler", "spider", "headless"}
	tablets = []string{"iPad", "Tablet"}
	phones  = []string{"Mobi", "iPhone", "iPod"}
)

func DescribeDevice(agent *string) Device {
	if agent == nil || strings.TrimSpace(*agent) == "" {
		return Device{Kind: "unknown"}
	}
	found := Device{Browser: firstMarker(*agent, browsers), System: firstMarker(*agent, systems)}
	switch {
	case containsAny(strings.ToLower(*agent), robots):
		found.Kind = "bot"
	case containsAny(*agent, tablets), strings.Contains(*agent, "Android") && !strings.Contains(*agent, "Mobile"):
		found.Kind = "tablet"
	case containsAny(*agent, phones):
		found.Kind = "mobile"
	case found.System != "":
		found.Kind = "desktop"
	default:
		found.Kind = "unknown"
	}
	return found
}

func (d Device) Label() string {
	switch {
	case d.Browser != "" && d.System != "":
		return d.Browser + " (" + d.System + ")"
	case d.Browser != "" || d.System != "":
		return d.Browser + d.System
	}
	return "Dispositivo desconhecido"
}

func deviceKey(agent, ip *string) string {
	device := DescribeDevice(agent)
	return strings.Join([]string{known(device.Browser), known(device.System), device.Kind, networkOf(ip)}, "|")
}

func networkOf(ip *string) string {
	if ip == nil {
		return known("")
	}
	address, err := netip.ParseAddr(strings.TrimSpace(*ip))
	if err != nil {
		return known("")
	}
	if address = address.Unmap(); address.Is4() {
		return netip.PrefixFrom(address, 24).Masked().String()
	}
	raw := address.As16()
	return fmt.Sprintf("%x:%x:%x::/48", uint16(raw[0])<<8|uint16(raw[1]), uint16(raw[2])<<8|uint16(raw[3]), uint16(raw[4])<<8|uint16(raw[5]))
}

func known(name string) string {
	if name == "" {
		return "unknown"
	}
	return name
}

func firstMarker(agent string, markers []marker) string {
	for _, candidate := range markers {
		if strings.Contains(agent, candidate.found) {
			return candidate.name
		}
	}
	return ""
}

func containsAny(text string, parts []string) bool {
	for _, part := range parts {
		if strings.Contains(text, part) {
			return true
		}
	}
	return false
}
