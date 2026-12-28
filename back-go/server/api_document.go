package server

import (
	"io"
	"net/http"

	"aphel/httpapi"
	"aphel/openapi"
)

const (
	documentPath = "/api/openapi.json"
	readerPath   = "/api/docs"
)

const documentReader = `<!doctype html>
<html>
<head>
    <title>Aphel API</title>
    <meta charset="utf-8"/>
    <meta name="viewport" content="width=device-width, initial-scale=1"/>
</head>
<body>
<script id="api-reference" data-url="` + documentPath + `"></script>
<script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
</body>
</html>
`

func mountDocument(router *httpapi.Router) {
	router.Handle(http.MethodGet, documentPath, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openapi.Platform)
	}))
	router.Handle(http.MethodGet, readerPath, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, documentReader)
	}))
}
