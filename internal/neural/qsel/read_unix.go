//go:build unix

package qsel

import (
	"fmt"
	"math"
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
	size := st.Size()
	if size == 0 {
		return nil, func() {}, nil
	}
	// 32 位元平台上 int 只有 32 位元：直接 int(size) 會截斷，4 GiB 加 1 位元組只映射到 1 位元組。
	if size < 0 || uint64(size) > uint64(math.MaxInt) {
		return nil, nil, fmt.Errorf("%s：檔案 %d 位元組，超出本機可映射的大小", path, size)
	}
	b, err := unix.Mmap(int(f.Fd()), 0, int(size), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return nil, nil, err
	}
	return b, func() { unix.Munmap(b) }, nil
}
