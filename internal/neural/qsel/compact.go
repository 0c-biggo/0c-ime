package qsel

import (
	"encoding/binary"
	"math"
)

// 精簡檔（qsel v3，選配，預設不產生）：同一個模型，但層內的 6 個線性層改存 binary16，
// 詞表的輸出層（與輸入嵌入共用的那一份）改存 int16＋每列一個 fp32 縮放。其餘張量（norm、bias、頭、嵌入以外的表）照原樣 fp32。
// 讀端見 platforms/neural/qsel/qsel.c。轉出的值不是 fp32 的位元相同結果，分數會有小差異。
const (
	versionCompact = 3
	dtF16          = 4
	dtI16Row       = 5
)

// isLayerMatrix 是層內 6 個線性層（q、k、v、o、up、down）的 slot。
func isLayerMatrix(slot int) bool {
	if slot < sLayer0 {
		return false
	}
	switch (slot - sLayer0) % sLayerStride {
	case lQ, lK, lV, lO, lUp, lDown:
		return true
	}
	return false
}

// halfBits 把 fp32 轉成 binary16（就近、平手進偶數）；超出範圍（捨入後無限大）或非有限值回報 false。
func halfBits(f float32) (uint16, bool) {
	b := math.Float32bits(f)
	sign := uint16(b>>16) & 0x8000
	exp := int(b>>23) & 0xff
	man := b & 0x7fffff
	if exp == 0xff {
		return 0, false
	}
	if exp == 0 { // fp32 的零與次正規數都比 binary16 最小的次正規數（2^-24）小得多：捨入成 0
		return sign, true
	}
	e := exp - 127 + 15
	if e >= 0x1f {
		return 0, false
	}
	if e <= 0 { // binary16 次正規數
		if e < -10 {
			return sign, true
		}
		m := man | 0x800000
		shift := uint(14 - e)
		h := m >> shift
		rem := m & (1<<shift - 1)
		half := uint32(1) << (shift - 1)
		if rem > half || (rem == half && h&1 == 1) {
			h++ // 進位到 0x400 正好是最小的正規數
		}
		return sign | uint16(h), true
	}
	h := uint32(e)<<10 | man>>13
	rem := man & 0x1fff
	if rem > 0x1000 || (rem == 0x1000 && h&1 == 1) {
		h++ // 尾數進位會連到指數；進到 0x7c00 就是無限大
	}
	if h >= 0x7c00 {
		return 0, false
	}
	return sign | uint16(h), true
}

// f16Matrix 把 fp32 矩陣的位元組轉成 binary16；任何值超出 binary16 範圍就拒絕。
func f16Matrix(src []byte, slot int) []byte {
	out := make([]byte, len(src)/2)
	for i := 0; i < len(src)/4; i++ {
		h, ok := halfBits(math.Float32frombits(binary.LittleEndian.Uint32(src[4*i:])))
		need(ok, "slot %d 的值放不進 binary16", slot)
		binary.LittleEndian.PutUint16(out[2*i:], h)
	}
	return out
}

// i16Rows 把 fp32 表 [rows][cols] 編成 int16 [rows][cols] 接 fp32 縮放 [rows]：
// sc＝max|w|/32767（fp32 除法；全零列為 0），q＝round-half-even(w/sc)（fp32 除法），夾在 ±32767。
func i16Rows(src []byte, rows, cols int, slot int) []byte {
	out := make([]byte, rows*cols*2+rows*4)
	for r := 0; r < rows; r++ {
		row := src[4*r*cols : 4*(r+1)*cols]
		var mx float32
		for i := 0; i < cols; i++ {
			w := math.Float32frombits(binary.LittleEndian.Uint32(row[4*i:]))
			need(!math.IsNaN(float64(w)) && !math.IsInf(float64(w), 0), "slot %d 有非有限值", slot)
			if a := float32(math.Abs(float64(w))); a > mx {
				mx = a
			}
		}
		sc := mx / float32(32767)
		binary.LittleEndian.PutUint32(out[rows*cols*2+4*r:], math.Float32bits(sc))
		if sc == 0 {
			continue
		}
		for i := 0; i < cols; i++ {
			w := math.Float32frombits(binary.LittleEndian.Uint32(row[4*i:]))
			q := math.RoundToEven(float64(w / sc))
			q = math.Max(-32767, math.Min(32767, q))
			binary.LittleEndian.PutUint16(out[2*(r*cols+i):], uint16(int16(q)))
		}
	}
	return out
}

// compactTensors 把轉好的 fp32 張量換成精簡格式。只收選字模型（補標點沒有詞表輸出層，沒有量過，不提供）。
func compactTensors(kind int, out []tensorOut) []tensorOut {
	need(kind == KindSelect, "精簡檔只支援選字模型")
	res := make([]tensorOut, 0, len(out))
	for _, t := range out {
		t := t
		switch {
		case isLayerMatrix(t.slot) && t.dtype == dtF32:
			src, slot := t.data, t.slot
			t.dtype, t.size = dtF16, t.size/2
			t.data = func() []byte { return f16Matrix(src(), slot) }
		case t.slot == sDecEmb && t.dtype == dtF32:
			src, slot, r, c := t.data, t.slot, t.rows, t.cols
			t.dtype, t.size = dtI16Row, r*c*2+r*4
			t.data = func() []byte { return i16Rows(src(), r, c, slot) }
		case t.slot == sOutQ && t.same >= 0 && t.dtype == dtF32:
			t.dtype, t.size = dtI16Row, t.rows*t.cols*2+t.rows*4
		}
		res = append(res, t)
	}
	return res
}
