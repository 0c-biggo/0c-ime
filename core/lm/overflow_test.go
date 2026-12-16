package lm

import (
	"math"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/binfmt"
)

// encodeOff 照 Encode 寫出模型，詞面位移換成 off。
func encodeOff(c *Compact, off []uint32) []byte {
	w := binfmt.NewWriter(magic, version)
	w.String(c.strs)
	w.U32s(off)
	w.F32s(c.uni)
	w.U32s(c.leftStart)
	w.Bytes8(c.right)
	w.Bytes8(c.q)
	return w.Finish()
}

// 詞面結尾位移要用無號寬整數和字串長度比較：32 位元平台上 int(uint32) 會變負數而通過檢查，
// 之後切字串時 panic。
func TestDecodeCompactRejectsOutOfRangeOffset(t *testing.T) {
	built, err := BuildCompact(map[string]float64{"一": 0.5, "二": 0.5}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := len(built.uni)
	if _, err := DecodeCompact(encodeOff(built, built.off)); err != nil {
		t.Fatalf("結尾恰好等於字串長度被拒絕：%v", err)
	}
	if int(built.off[n]) != len(built.strs) {
		t.Fatalf("夾具：結尾位移 %d、字串長度 %d", built.off[n], len(built.strs))
	}
	for name, last := range map[string]uint32{
		"超出一位元組":  uint32(len(built.strs)) + 1,
		"32 位元負數": math.MaxInt32 + 1,
		"最大值":     math.MaxUint32,
	} {
		off := append([]uint32(nil), built.off...)
		off[n] = last
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s：panic %v", name, r)
				}
			}()
			if _, err := DecodeCompact(encodeOff(built, off)); err == nil {
				t.Errorf("%s：結尾位移 %d 被接受", name, last)
			}
		}()
	}
	// 倒退的位移
	off := append([]uint32(nil), built.off...)
	off[0] = off[1] + 1
	if _, err := DecodeCompact(encodeOff(built, off)); err == nil || !strings.Contains(err.Error(), "位移") {
		t.Errorf("倒退的位移：%v", err)
	}
}
