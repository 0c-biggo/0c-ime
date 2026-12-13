//go:build unix

package qsel

import (
	"os"

	"golang.org/x/sys/unix"
)

// readModel 以唯讀 mmap 讀 model.onnx：130 MB 的權重不進 Go 的 heap（轉檔的尖峰記憶體只剩一兩個張量）。
func readModel(path string) ([]byte, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if st.Size() == 0 {
		return nil, func() {}, nil
	}
	b, err := unix.Mmap(int(f.Fd()), 0, int(st.Size()), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return nil, nil, err
	}
	return b, func() { unix.Munmap(b) }, nil
}
