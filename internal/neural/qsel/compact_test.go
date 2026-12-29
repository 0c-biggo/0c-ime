package qsel

import (
	"encoding/binary"
	"math"
	"math/rand"
	"sort"
	"testing"
)

// halfValue 把 binary16 位元解成 float64（精確）。
func halfValue(h uint16) float64 {
	s := 1.0
	if h&0x8000 != 0 {
		s = -1
	}
	e, m := int(h>>10)&0x1f, float64(h&0x3ff)
	if e == 0 {
		return s * m * math.Ldexp(1, -24)
	}
	return s * (1 + m/1024) * math.Ldexp(1, e-15)
}

// 與參考做法比：在相鄰兩個 binary16 之間取較近者，平手取尾數為偶數者。
func refHalf(f float32) (uint16, bool) {
	a := math.Abs(float64(f))
	if a >= 65520 { // 65504 與下一個（2^16）的中點；平手進偶數（無限大那一側），故 ≥ 就溢位
		return 0, false
	}
	var sign uint16
	if math.Signbit(float64(f)) {
		sign = 0x8000
	}
	// halfValue 遞增，二分搜尋不大於 a 的最大值。逐一往上找在沒有硬體浮點的
	// i386（GO386=softfloat）要跑 8 分鐘以上，會碰到 go test 的 10 分鐘上限。
	lo := uint16(sort.Search(0x7bff, func(i int) bool { return halfValue(uint16(i)+1) > a }))
	hi := lo + 1
	dl, dh := a-halfValue(lo), halfValue(hi)-a
	switch {
	case dl < dh:
		return sign | lo, true
	case dh < dl:
		return sign | hi, true
	case lo&1 == 0:
		return sign | lo, true
	}
	return sign | hi, true
}

func TestHalfBitsRoundTripAndTies(t *testing.T) {
	for h := 0; h < 0x7c00; h++ { // 每個有限的 binary16 值轉回去必須是自己（兩種符號）
		v := float32(halfValue(uint16(h)))
		for _, sg := range []uint16{0, 0x8000} {
			x := v
			if sg != 0 {
				x = -v
			}
			got, ok := halfBits(x)
			if !ok || got != uint16(h)|sg {
				t.Fatalf("round trip %#x: got %#x ok=%v", h, got, ok)
			}
		}
	}
	// 每對相鄰值的中點（精確平手）與中點上下各一個 fp32 單位
	for h := 0; h < 0x7bff; h++ {
		mid := float32((halfValue(uint16(h)) + halfValue(uint16(h+1))) / 2)
		for _, x := range []float32{math.Nextafter32(mid, 0), mid, math.Nextafter32(mid, float32(math.Inf(1)))} {
			got, ok := halfBits(x)
			want, wok := refHalf(x)
			if ok != wok || got != want {
				t.Fatalf("near midpoint of %#x: %g got %#x/%v want %#x/%v", h, x, got, ok, want, wok)
			}
		}
	}
}

func TestHalfBitsRandomAndEdges(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	cases := []float32{0, float32(math.Copysign(0, -1)), 65504, 65519.99, 65520, 1e9, 1e-8, 5.960464e-8, 2.9802322e-8, 2.9802324e-8, 6.1035156e-5, 6.1e-5, -0.1}
	for i := 0; i < 20000; i++ {
		cases = append(cases, math.Float32frombits(r.Uint32()&0x807fffff|uint32(r.Intn(60)+90)<<23))
	}
	for _, x := range cases {
		if math.IsInf(float64(x), 0) || math.IsNaN(float64(x)) {
			continue
		}
		got, ok := halfBits(x)
		want, wok := refHalf(x)
		if ok != wok || (ok && got != want) {
			t.Fatalf("%g (%#x): got %#x/%v want %#x/%v", x, math.Float32bits(x), got, ok, want, wok)
		}
	}
	for _, x := range []float32{float32(math.Inf(1)), float32(math.NaN())} {
		if _, ok := halfBits(x); ok {
			t.Fatalf("%g must be refused", x)
		}
	}
}

func TestI16Rows(t *testing.T) {
	rows, cols := 4, 32
	w := make([]float32, rows*cols)
	r := rand.New(rand.NewSource(2))
	for i := range w {
		w[i] = float32(r.NormFloat64()) * 0.1
	}
	for i := 0; i < cols; i++ { // 第 2 列全零
		w[cols+i] = 0
	}
	w[2*cols+5] = 7.5 // 第 3 列有個大值：縮放＝7.5/32767，該值編成 ±32767
	w[3*cols+9] = -3
	src := f32bytes(w)
	out := i16Rows(src, rows, cols, 4)
	if len(out) != rows*cols*2+rows*4 {
		t.Fatalf("size %d", len(out))
	}
	sc := func(r int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(out[rows*cols*2+4*r:])) }
	if sc(1) != 0 {
		t.Fatalf("zero row scale %g", sc(1))
	}
	for rr := 0; rr < rows; rr++ {
		var mx float32
		for i := 0; i < cols; i++ {
			mx = float32(math.Max(float64(mx), math.Abs(float64(w[rr*cols+i]))))
		}
		if sc(rr) != mx/float32(32767) {
			t.Fatalf("row %d scale %g want %g", rr, sc(rr), mx/float32(32767))
		}
		for i := 0; i < cols; i++ {
			q := int16(binary.LittleEndian.Uint16(out[2*(rr*cols+i):]))
			if sc(rr) == 0 {
				if q != 0 {
					t.Fatal("zero row q")
				}
				continue
			}
			if q < -32767 || math.Abs(float64(w[rr*cols+i])-float64(q)*float64(sc(rr))) > float64(sc(rr))*0.5001 {
				t.Fatalf("row %d col %d: q %d scale %g w %g", rr, i, q, sc(rr), w[rr*cols+i])
			}
		}
	}
	if q := int16(binary.LittleEndian.Uint16(out[2*(2*cols+5):])); q != 32767 {
		t.Fatalf("max element q %d", q)
	}
	if q := int16(binary.LittleEndian.Uint16(out[2*(3*cols+9):])); q != -32767 {
		t.Fatalf("min element q %d", q)
	}
}

func TestCompactTensors(t *testing.T) {
	mk := func(slot, dt, rows, cols, same int) tensorOut {
		sz := 4 * rows * cols
		return tensorOut{slot: slot, dtype: dt, rows: rows, cols: cols, size: sz, same: same,
			data: func() []byte { return make([]byte, sz) }}
	}
	in := []tensorOut{mk(sHeadDense, dtF32, 8, 8, -1), mk(sDecEmb, dtF32, 6, 32, -1), mk(sOutQ, dtF32, 6, 32, sDecEmb),
		mk(sLayer0+lQ, dtF32, 8, 8, -1), mk(sLayer0+lMLPNorm, dtF32, 1, 8, -1), mk(sLayer0+lDown, dtF32, 8, 16, -1)}
	out := compactTensors(KindSelect, in)
	want := map[int]int{sHeadDense: dtF32, sDecEmb: dtI16Row, sOutQ: dtI16Row, sLayer0 + lQ: dtF16, sLayer0 + lMLPNorm: dtF32, sLayer0 + lDown: dtF16}
	for _, o := range out {
		if o.dtype != want[o.slot] {
			t.Errorf("slot %d dtype %d want %d", o.slot, o.dtype, want[o.slot])
		}
		if o.same < 0 && len(o.data()) != o.size {
			t.Errorf("slot %d data %d bytes, size %d", o.slot, len(o.data()), o.size)
		}
	}
	if out[2].size != out[1].size {
		t.Error("tied output table must have the same size as the embedding")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("punct model must be refused")
			}
		}()
		compactTensors(KindPunct, in)
	}()
	big := make([]byte, 4)
	binary.LittleEndian.PutUint32(big, math.Float32bits(70000))
	func() {
		defer func() {
			if recover() == nil {
				t.Error("out-of-range value must be refused")
			}
		}()
		f16Matrix(big, 18)
	}()
}

func TestDefaultDesktopFormat(t *testing.T) {
	if !useCompact(KindSelect, nil) || useCompact(KindPunct, nil) {
		t.Fatal("desktop defaults must select v3 for selection and v2 for punctuation")
	}
	fp32 := false
	if useCompact(KindSelect, &fp32) {
		t.Fatal("explicit FP32 selection must override the default")
	}
}
