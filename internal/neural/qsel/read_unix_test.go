//go:build unix

package qsel

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestReadModelSizes(t *testing.T) {
	dir := t.TempDir()
	// 一般檔案：整份映射進來
	small := filepath.Join(dir, "small.onnx")
	if err := os.WriteFile(small, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, done, err := readModel(small)
	if err != nil || string(b) != "model" {
		t.Fatalf("一般檔案：%q、%v", b, err)
	}
	done()
	// 空檔案：維持原本的行為，回傳空內容、不出錯
	empty := filepath.Join(dir, "empty.onnx")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	b, done, err = readModel(empty)
	if err != nil || len(b) != 0 || done == nil {
		t.Fatalf("空檔案：%d 位元組、%v", len(b), err)
	}
	done()
	// 超過 32 位元可表示範圍的稀疏檔：32 位元平台要明確拒絕，不能只映射前段
	big := filepath.Join(dir, "big.onnx")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	const size = 1<<32 + 1
	if err := f.Truncate(size); err != nil {
		f.Close()
		t.Skipf("檔案系統不支援 %d 位元組的稀疏檔：%v", int64(size), err)
	}
	f.Close()
	b, done, err = readModel(big)
	if uint64(size) > uint64(math.MaxInt) {
		if err == nil {
			done()
			t.Fatalf("32 位元平台映射了 %d 位元組，應拒絕", len(b))
		}
		return
	}
	if err != nil {
		t.Skipf("無法映射 %d 位元組（可能是位址空間限制）：%v", int64(size), err)
	}
	defer done()
	if uint64(len(b)) != size {
		t.Fatalf("映射 %d 位元組，檔案有 %d", len(b), int64(size))
	}
}
