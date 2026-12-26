package tables

import (
	"encoding/binary"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// tabFile 依 tab.go 開頭寫的格式產生 liu-uni.tab（沒有用真的檔案驗過）。pad 是每一段補齊時多出來的位元組。
// 同一格（前兩鍵相同）裡不照第三、四鍵排：真的檔案不保證有排。
func tabFile(list []entry, pad int) []byte {
	list = slices.Clone(list)
	index := func(e entry) (keys [4]int) {
		for i := range len(e.code) {
			keys[i] = strings.IndexByte(tabKeys, e.code[i])
		}
		return keys
	}
	slices.SortStableFunc(list, func(a, b entry) int { x, y := index(a), index(b); return slices.Compare(x[:2], y[:2]) })
	n := len(list)
	starts := make([]uint16, 1025)
	high, low := make([]byte, (2*n+7)/8+pad), make([]byte, 0, 3*n)
	for w, e := range list {
		k, r := index(e), []rune(e.text)[0]
		for i := k[0]*32 + k[1] + 1; i < len(starts); i++ {
			starts[i]++
		}
		high[w/4] |= byte(r>>14) << (6 - w%4*2)
		record := k[2]<<19 | k[3]<<14 | int(r&0x3fff)
		low = append(low, byte(record>>16), byte(record>>8), byte(record))
	}
	flags := (n+7)/8 + pad
	starts[0], starts[1], starts[2], starts[3] = 2050, uint16(len(high)), uint16(n), uint16(flags)
	var out []byte
	for _, s := range starts {
		out = binary.LittleEndian.AppendUint16(out, s)
	}
	out = append(out, high...)
	out = append(out, slices.Repeat([]byte{0xa5}, 2*flags)...)
	return append(out, low...)
}

// tabSample 編出 count 項：每一種碼長都有，也有一個碼好幾個字。
func tabSample(count int) []entry {
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[entry]bool{}
	var list []entry
	for len(list) < count {
		code := make([]byte, 1+r.IntN(4))
		for i := range code {
			code[i] = tabKeys[1+r.IntN(31)]
		}
		e := entry{string(code), string(rune([]int{0x3041, 0x4e00, 0xe000}[r.IntN(3)] + r.IntN(80)))}
		if !seen[e] {
			seen[e] = true
			list = append(list, e)
		}
	}
	return list
}

func TestTab(t *testing.T) {
	list := tabSample(3001)
	list = append(list, entry{"zz", "火"}, entry{"zz", "水"}, entry{"zz", "人"})
	want := map[string][]string{}
	for _, e := range list {
		want[e.code] = append(want[e.code], e.text)
	}
	for name, data := range map[string][]byte{
		"照位元數補齊": tabFile(list, 0), "多補一個位元組": tabFile(list, 1), "後面還有別的資料": append(tabFile(list, 0), strings.Repeat("垃圾", 500)...),
	} {
		table, err := Parse(KindLingmi, data)
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		got := map[string][]string{}
		for _, e := range table.entries {
			got[e.code] = append(got[e.code], e.text)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s：讀出 %d 個碼，要 %d 個", name, len(got), len(want))
		}
		b, err := table.Encode(KindLingmi, SourceFile, "liu-uni.tab", importedAt)
		if err != nil {
			t.Fatal(err)
		}
		m, err := decode(KindLingmi, b)
		if err != nil || m.Title != "嘸蝦米" || m.Longest != 4 || m.Entries != len(list) || m.Keys != "',.[]abcdefghijklmnopqrstuvwxyz" || m.SelectionKeys != "0123456789" {
			t.Fatalf("%s：%v %+v", name, err, m)
		}
	}
	if _, err := Parse(KindTable, tabFile(list, 0)); err == nil || err.Error() != "讀不懂這個檔案，請選 .cin。" {
		t.Fatal(err)
	}
}

// 壞掉的檔案要說讀不懂，不能當掉，也不能收下一份錯字。
func TestTabBroken(t *testing.T) {
	good := tabFile(tabSample(3000), 0)
	edit := func(f func(b []byte) []byte) []byte { return f(slices.Clone(good)) }
	for name, data := range map[string][]byte{
		"只有索引":    good[:2048],
		"少了最後面":   good[:len(good)-40],
		"索引沒有照順序": edit(func(b []byte) []byte { b[2*500+1] = 0xff; return b }),
		"沒有任何一項":  make([]byte, 5000),
		"項數比檔案多":  edit(func(b []byte) []byte { binary.LittleEndian.PutUint16(b[2048:], 65535); return b }),
		"字的部分被換掉": edit(func(b []byte) []byte {
			r := rand.New(rand.NewPCG(3, 4))
			for i := 2050; i < len(b); i++ {
				b[i] = byte(r.Uint32())
			}
			return b
		}),
		"記錄錯開一個位元組": edit(func(b []byte) []byte { b[6]++; return append(b, 0, 0) }),
		"前面少一個位元組":  good[1:],
	} {
		if table, err := Parse(KindLingmi, data); err == nil || err.Error() != "讀不懂這個檔案，請選 .cin 或 liu-uni.tab。" {
			t.Errorf("%s：%v %v", name, err, table != nil)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(sample))
	f.Add(tabFile(tabSample(40), 1))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, kind := range []string{KindLingmi, KindTable} {
			table, err := Parse(kind, data)
			if err != nil {
				continue
			}
			b, err := table.Encode(kind, SourceFile, "", importedAt)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := decode(kind, b); err != nil {
				t.Fatal(err)
			}
		}
	})
}
