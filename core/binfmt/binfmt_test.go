package binfmt

import (
	"math"
	"testing"
)

const testMagic = "ZCTEST\x00\x00"

// pack 寫一個元素數為 n、後面跟著 data 的區段（n 與 data 長度可以故意不一致）。
func pack(n uint32, data []byte) []byte {
	w := NewWriter(testMagic, 1)
	w.U32(n)
	w.buf = append(w.buf, data...)
	return w.Finish()
}

// 元素數超出 32 位元 int、或乘上元素寬度後溢位時，都要回報截斷，不能依錯誤長度配置記憶體。
func TestCountRejectsOverflow(t *testing.T) {
	readers := map[string]func(*Reader) int{
		"U16s":   func(r *Reader) int { return len(r.U16s()) },
		"U32s":   func(r *Reader) int { return len(r.U32s()) },
		"U64s":   func(r *Reader) int { return len(r.U64s()) },
		"F32s":   func(r *Reader) int { return len(r.F32s()) },
		"Bytes8": func(r *Reader) int { return len(r.Bytes8()) },
		"String": func(r *Reader) int { return len(r.String()) },
		"View4":  func(r *Reader) int { return len(r.View(4)) },
		"View8":  func(r *Reader) int { return len(r.View(8)) },
	}
	counts := []uint32{
		math.MaxUint32,
		math.MaxInt32 + 1, // 32 位元 int 會變負數
		1<<30 + 1,         // ×4 在 32 位元 int 溢位成 4
		1<<29 + 1,         // ×8 在 32 位元 int 溢位成 8
		1<<31 + 1,         // ×2 在 32 位元 int 溢位成 2
	}
	for name, read := range readers {
		for _, n := range counts {
			// 剩下 8 位元組：剛好等於溢位後的小乘積，舊的檢查會放行
			r := NewReader(pack(n, make([]byte, 8)), testMagic, 1)
			if got := read(r); got != 0 || r.Err == nil {
				t.Errorf("%s 元素數 %d：讀出 %d、錯誤 %v，應該回報截斷", name, n, got, r.Err)
			}
		}
	}
}

func TestCountBoundaries(t *testing.T) {
	// 空欄位
	r := NewReader(pack(0, nil), testMagic, 1)
	if got := r.U32s(); len(got) != 0 || r.Done() != nil {
		t.Fatalf("空欄位：%v、%v", got, r.Err)
	}
	// 剛好用完剩下的資料
	r = NewReader(pack(2, []byte{1, 0, 0, 0, 2, 0, 0, 0}), testMagic, 1)
	if got := r.U32s(); len(got) != 2 || got[0] != 1 || got[1] != 2 || r.Done() != nil {
		t.Fatalf("剛好用完：%v、%v", got, r.Err)
	}
	r = NewReader(pack(2, []byte{1, 0, 0, 0, 2, 0, 0, 0}), testMagic, 1)
	if got := r.View(4); len(got) != 8 || r.Done() != nil {
		t.Fatalf("View 剛好用完：%v、%v", got, r.Err)
	}
	// 差一個元素
	r = NewReader(pack(3, []byte{1, 0, 0, 0, 2, 0, 0, 0}), testMagic, 1)
	if got := r.U32s(); len(got) != 0 || r.Err == nil {
		t.Fatalf("少一個元素：%v、%v", got, r.Err)
	}
}

// 第一個錯誤要保留，之後的讀取回傳零值，不覆寫錯誤。
func TestCountKeepsFirstError(t *testing.T) {
	r := NewReader(pack(math.MaxUint32, nil), testMagic, 1)
	r.U32s()
	first := r.Err
	if first == nil {
		t.Fatal("過大的元素數沒有回報錯誤")
	}
	if got := r.View(4); got != nil || r.Err != first {
		t.Fatalf("錯誤之後仍讀出 %v，錯誤變成 %v", got, r.Err)
	}
	r = NewReader(pack(1, []byte{0}), testMagic, 1)
	if got := r.View(0); got != nil || r.Err == nil {
		t.Fatalf("元素寬度 0：%v、%v", got, r.Err)
	}
}

func TestNewReaderVersionsNoVersions(t *testing.T) {
	w := NewWriter("TESTMAGC", 1)
	w.String("x")
	r := NewReaderVersions(w.Finish(), "TESTMAGC")
	if r.Err == nil {
		t.Fatal("沒有指定版本應回錯誤，不是 panic 或通過")
	}
	if r2 := NewReaderVersions(w.Finish(), "TESTMAGC", 1); r2.Err != nil || r2.Version != 1 {
		t.Fatalf("單一版本應可讀：%v", r2.Err)
	}
}
