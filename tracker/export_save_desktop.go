//go:build !js

package main

import (
	"os"
	"path/filepath"
	"strings"
)

const exportSaveLabel = "Save"

func saveExport(result exportResult) (string, error) {
	ext := filepath.Ext(result.name)
	file, err := os.CreateTemp(".", strings.TrimSuffix(result.name, ext)+"-*"+ext)
	if err != nil {
		return "", err
	}
	_, err = file.Write(result.data)
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return "Saved " + file.Name(), nil
}
