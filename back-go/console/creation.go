package console

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/installer"
	"aphel/tenancy"
)

func (c *Console) readTenant(w http.ResponseWriter, r *http.Request) (tenancy.Registration, *installer.Request, error) {
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, largestForm))
	if err != nil {
		return tenancy.Registration{}, nil, fault.New(fault.TooLarge, "payload_too_large", "the request body is larger than this route accepts")
	}
	again := func() { r.Body = io.NopCloser(bytes.NewReader(content)) }
	again()
	chosen, err := httpapi.Body[createMode](w, r)
	if err != nil {
		return tenancy.Registration{}, nil, err
	}
	again()
	if chosen.Mode == blank {
		request, err := httpapi.Body[blankTenant](w, r)
		if err != nil {
			return tenancy.Registration{}, nil, err
		}
		wanted, err := request.registration()
		return wanted, nil, err
	}
	request, err := httpapi.Body[configuredTenant](w, r)
	if err != nil {
		return tenancy.Registration{}, nil, err
	}
	if err := checkPassword(request.Password); err != nil {
		return tenancy.Registration{}, nil, err
	}
	install := request.installation()
	wanted := tenancy.Registration{Slug: strings.TrimSpace(request.Slug), Name: request.Name, Hosts: []string{request.Host}}
	return wanted, install, install.Selected(c.Control.App)
}
