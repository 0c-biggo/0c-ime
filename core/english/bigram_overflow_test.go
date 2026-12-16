package english

import (
	"encoding/binary"
	"math"
	"reflect"
	"testing"
)

// 左詞數量要先用原始無號值檢查再轉 int：32 位元平台上 int(uint32) 會變負數，建切片時 panic。
func TestDecodeBigramsRejectsHugeLeftCount(t *testing.T) {
	for _, lefts := range []uint32{MaxBigramPairs + 1, math.MaxInt32 + 1, math.MaxUint32} {
		data := binary.LittleEndian.AppendUint32(append([]byte(nil), magicBigrams...), lefts)
		data = append(data, make([]byte, 16)...)
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("左詞數 %d：panic %v", lefts, r)
				}
			}()
			if _, err := DecodeBigrams(data); err == nil {
				t.Errorf("左詞數 %d 被接受", lefts)
			}
		}()
	}
	b, err := NewBigrams([3][]Pair{
		EnglishEnglish: {{"of", "the", 30}, {"in", "the", 29}},
		ChineseEnglish: {{"我", "ok", 80}},
		EnglishChinese: {{"ai", "晶片", 50}},
	})
	if err != nil {
		t.Fatal(err)
	}
	data := b.Encode()
	back, err := DecodeBigrams(data)
	if err != nil || !reflect.DeepEqual(back, b) {
		t.Fatalf("正常詞對來回：%v", err)
	}
	for cut := len(magicBigrams); cut < len(data); cut++ {
		if _, err := DecodeBigrams(data[:cut]); err == nil {
			t.Errorf("截斷到 %d 位元組被接受", cut)
		}
	}
}
