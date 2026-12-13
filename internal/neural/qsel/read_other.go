//go:build !unix

package qsel

import "os"

func readModel(path string) ([]byte, func(), error) {
	b, err := os.ReadFile(path)
	return b, func() {}, err
}
