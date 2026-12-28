package guest

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"slices"
	"strings"

	"aphel/contracts/certificates"
	"aphel/fault"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
)

const (
	codeCertificateInvalid = "plugin_certificate_send_invalid"
	longestFormField       = 64
	largestSigned          = 1 << 20
	signersAtOnce          = 4
)

var signers = make(chan struct{}, signersAtOnce)

func (c *call) signBytes(ctx context.Context, name, algorithm string, content []byte) (*Signature, error) {
	if len(content) > largestSigned {
		return nil, invalid("signing input exceeds 1 MiB")
	}
	setting := c.plugin.Manifest.Setting(name)
	if setting == nil || setting.Kind != manifest.TLSIdentity && setting.Kind != manifest.SigningIdentity || !slices.Contains(setting.SigningAlgorithms, algorithm) {
		return nil, fault.New(fault.Forbidden, "plugin_signing_not_allowed", "identity or signing algorithm is not declared")
	}
	pem, err := configured(ctx, c.plugin.Key, setting, "signing identity is not configured")
	if err != nil {
		return nil, err
	}
	select {
	case signers <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-signers }()
	return bundle.Sign(pem, algorithm, content)
}

func formField(name string) bool {
	return name != "" && len(name) <= longestFormField && strings.Trim(name, letterDigits+"_-") == ""
}

func (c *call) checkSending(certificate, fileField, passwordField string, request *HTTPRequest) (kind, id string, address *url.URL, err error) {
	refuse := func(message string) error { return fault.New(fault.Validation, codeCertificateInvalid, message) }
	if !formField(fileField) || !formField(passwordField) || fileField == passwordField {
		return "", "", nil, refuse("the form field names must be distinct letters, digits, _ or -")
	}
	if request.Body != nil || request.ClientIdentity != nil {
		return "", "", nil, refuse("the request must have no body and no client identity")
	}
	if slices.ContainsFunc(request.Headers, func(header Pair) bool { return strings.EqualFold(header[0], "content-type") }) {
		return "", "", nil, refuse("the host sets the content type")
	}
	kind, id, valid := certificates.ParseIdentity(certificate)
	if !valid {
		return "", "", nil, refuse("the certificate must be record:<record type>:<record id>")
	}
	address, err = url.Parse(request.URL)
	if err != nil || address.Host == "" {
		return "", "", nil, refuse("the URL is invalid")
	}
	declared := c.plugin.Manifest
	if address.Scheme != "https" || !declared.SettingHostAllowed(c.plugin.Settings, address.Hostname()) {
		if err := originAllowed(address, declared.HTTP.CertificateOrigins); err != nil {
			return "", "", nil, err
		}
	}
	if !slices.Contains(declared.Requires, certificates.Use) && !slices.Contains(declared.OptionalRequires, certificates.Use) {
		return "", "", nil, fault.New(fault.Forbidden, codeCertificateInvalid, "the plugin does not declare certificates.use")
	}
	return kind, id, address, nil
}

func (c *call) sendCertificate(ctx context.Context, certificate, fileField, passwordField string, request HTTPRequest) (*HTTPResponse, error) {
	kind, id, address, err := c.checkSending(certificate, fileField, passwordField, &request)
	if err != nil {
		return nil, err
	}
	provider, err := identities(ctx)
	if err != nil {
		return nil, err
	}
	content, password, err := provider.Export(ctx, kind, id, "PKCS#12 to "+origin(address)+" ("+c.plugin.Key+")")
	if err != nil {
		return nil, err
	}
	body, contentType, err := certificateForm(passwordField, password, fileField, content)
	if err != nil {
		return nil, err
	}
	request.Headers, request.Body = append(request.Headers, Pair{"content-type", contentType}), body
	return fetch(ctx, c.plugin, true, &request)
}

func certificateForm(passwordField, password, fileField string, content []byte) (body []byte, contentType string, err error) {
	var written bytes.Buffer
	form := multipart.NewWriter(&written)
	if err := form.WriteField(passwordField, password); err != nil {
		return nil, "", err
	}
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="` + fileField + `"; filename="certificate.pfx"`}, "Content-Type": {"application/x-pkcs12"},
	})
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(content); err != nil {
		return nil, "", err
	}
	return written.Bytes(), form.FormDataContentType(), form.Close()
}
