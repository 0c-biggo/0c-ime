package main

import (
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/product"
)

func defaultDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), product.WindowsData) }
