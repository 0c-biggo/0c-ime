package lexicon

import (
	"bytes"
	"math"
	"testing"

	"github.com/0c-biggo/0c-ime/core/binfmt"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func TestV2LMIDRoundTrip(t *testing.T) {
	c, err := Build([]Entry{
		{Surface: "你", Reading: []zhuyin.Syllable{"ㄋㄧˇ"}, PRW: 0.9},
		{Surface: "好", Reading: []zhuyin.Syllable{"ㄏㄠˇ"}, PRW: 0.8},
		{Surface: "你好", Reading: []zhuyin.Syllable{"ㄋㄧˇ", "ㄏㄠˇ"}, PRW: 0.7},
	})
	if err != nil {
		t.Fatal(err)
	}
	find := func(s string) (uint32, bool) {
		if s == "好" {
			return 0, false
		}
		return uint32(len(s)), true
	}
	v2 := c.EncodeLM(find, 0xdeadbeef)
	d, err := Decode(v2)
	if err != nil {
		t.Fatal(err)
	}
	if d.lmCRC != 0xdeadbeef || len(d.lmID) != 4*c.Len() {
		t.Fatalf("v2 欄位不對 crc=%x ids=%d", d.lmCRC, len(d.lmID))
	}
	for i := 0; i < d.Len(); i++ {
		want := uint32(math.MaxUint32)
		if id, ok := find(d.surface(i)); ok {
			want = id
		}
		if got := u32(d.lmID, i); got != want {
			t.Fatalf("詞條 %d lm_id %d 期望 %d", i, got, want)
		}
	}
	// v2 的查詢結果與 v1 相同；v1 重新編碼不含 lm_id
	if got := d.Exact([]zhuyin.Syllable{"ㄋㄧˇ"}); len(got) != 1 || got[0].Surface != "你" {
		t.Fatalf("Exact=%v", got)
	}
	if !bytes.Equal(d.Encode(), c.Encode()) {
		t.Fatal("v2 解回再寫 v1 應與原 v1 相同")
	}
	// 缺 lm_id 欄的 v2（截斷）必須被拒絕
	if _, err := Decode(v2[:len(v2)-8]); err == nil {
		t.Fatal("截斷的 v2 應失敗")
	}
}

// v2 的詞 ID 欄筆數與詞條數不符（CRC 與其他欄都合法）必須被拒絕。
func TestV2LMIDLengthMismatch(t *testing.T) {
	c, err := Build([]Entry{
		{Surface: "你", Reading: []zhuyin.Syllable{"ㄋㄧˇ"}, PRW: 0.9},
		{Surface: "好", Reading: []zhuyin.Syllable{"ㄏㄠˇ"}, PRW: 0.8},
	})
	if err != nil {
		t.Fatal(err)
	}
	w := binfmt.NewWriter(magic, versionLM)
	w.String(sylString(c.syls))
	w.Raw(len(c.rd)/2, c.rd)
	w.Raw(c.n, c.rdOff)
	w.Raw(c.n, c.sfOff)
	w.Raw(c.n, c.sfLen)
	w.Raw(c.n, c.rdLen)
	w.Raw(c.n, c.flags)
	w.Raw(c.n, c.prw)
	w.String(c.strs)
	w.Raw(c.n, c.byText)
	w.U32s(make([]uint32, c.n-1)) // 少一筆
	w.U32s([]uint32{1})
	if _, err := Decode(w.Finish()); err == nil {
		t.Fatal("詞 ID 欄筆數不符應失敗")
	}
}
