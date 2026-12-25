package main

import (
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/product"
)

func defaultDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, product.LinuxData)
}
