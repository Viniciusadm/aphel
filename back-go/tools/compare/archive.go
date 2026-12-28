package main

import (
	"archive/zip"
	"bytes"
	"io"
)

func unpacked(raw []byte) (any, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	files := map[string]any{}
	for _, file := range archive.File {
		content, err := file.Open()
		if err != nil {
			return nil, err
		}
		text, err := io.ReadAll(content)
		if err != nil {
			return nil, err
		}
		files[file.Name] = string(text)
	}
	return files, nil
}
