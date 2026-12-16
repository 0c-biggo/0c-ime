package lexicon

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/0c-biggo/0c-ime/core/binfmt"
)

// encodeByText 照 Encode 寫出詞庫，只把最後一筆詞面索引換成 last。
func encodeByText(c *Compact, last uint32) []byte {
	byText := append([]byte(nil), c.byText...)
	binary.LittleEndian.PutUint32(byText[len(byText)-4:], last)
	w := binfmt.NewWriter(magic, version)
	w.String(sylString(c.syls))
	w.Raw(len(c.rd)/2, c.rd)
	for _, col := range [][]byte{c.rdOff, c.sfOff, c.sfLen, c.rdLen, c.flags, c.prw} {
		w.Raw(c.n, col)
	}
	w.String(c.strs)
	w.Raw(c.n, byText)
	return w.Finish()
}

// 詞面索引不能轉成 int 再比較：32 位元平台上 ≥ 2^31 的索引會變負數而通過檢查。
func TestMapRejectsOutOfRangeTextIndex(t *testing.T) {
	c, err := Build(toyEntries(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(encodeByText(c, uint32(c.n-1))); err != nil {
		t.Fatalf("最後一筆有效索引被拒絕：%v", err)
	}
	for _, bad := range []uint32{uint32(c.n), math.MaxInt32 + 1, math.MaxUint32} {
		if _, err := Decode(encodeByText(c, bad)); err == nil {
			t.Errorf("詞面索引 %d（詞條數 %d）被接受", bad, c.n)
		}
	}
}
