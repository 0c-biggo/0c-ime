package main

import (
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/product"
)

func offlineEngine(base string) (string, string) {
	if exe, data, ok := enginedir.Resolve(base); ok {
		return exe, data
	}
	app := installedApp()
	return filepath.Join(app, "Contents/MacOS/"+product.ID+"-server"), filepath.Join(app, "Contents/Resources/data")
}
