package openapi

import _ "embed"

var (
	//go:embed platform.json
	Platform []byte
	//go:embed console.json
	Console []byte
)
