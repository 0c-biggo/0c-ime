//go:build nativecheck

package nativecheck

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
)

func TestLookup(t *testing.T) {
	run := func(t *testing.T, l *lexicon.Compact) {
		path := filepath.Join(t.TempDir(), "lexicon.bin")
		if err := os.WriteFile(path, l.Encode(), 0600); err != nil {
			t.Fatal(err)
		}
		var keys, want bytes.Buffer
		fmt.Fprintln(&want, l.Len(), l.LongestWord())
		queries := 0
		query := func(mode byte, seq []zhuyin.Syllable) {
			queries++
			keys.WriteByte(mode)
			for _, s := range seq {
				keys.WriteString(layout.Standard.Keys(s))
			}
			keys.WriteByte('\n')
			var entries []lexicon.Entry
			if mode == '+' {
				entries = l.Prefixed(seq)
			} else {
				entries = l.Exact(seq)
			}
			fmt.Fprintln(&want, len(entries))
			for _, e := range entries {
				fmt.Fprintf(&want, "%s %08x %d %d %s\n", e.Surface, math.Float32bits(float32(e.PRW)), btoi(e.Correction), btoi(e.Rare), zhuyin.Key(e.Reading))
			}
		}
		query('=', nil)
		query('=', zhuyin.ParseReading("ㄅㄩˇ"))
		query('+', zhuyin.ParseReading("ㄅㄩˇ"))
		// 每個不同的完整讀音和首音節恰好查一次，兩種查法分別走過全部詞條。
		var last string
		var first zhuyin.Syllable
		l.All(func(e lexicon.Entry) {
			if first != e.Reading[0] {
				first = e.Reading[0]
				query('+', e.Reading[:1])
			}
			if key := zhuyin.Key(e.Reading); key != last {
				query('=', e.Reading)
				last = key
			}
		})
		check(t, driver(t, "lookup", path), &keys, &want)
		t.Logf("%d 筆詞條，%d 次查詢", l.Len(), queries)
	}
	t.Run("toy", func(t *testing.T) { run(t, fixture(t)) })
	t.Run("empty", func(t *testing.T) {
		l, err := lexicon.Build(nil)
		if err != nil {
			t.Fatal(err)
		}
		run(t, l)
	})
	if dir := os.Getenv("ZC_NATIVE_DATA"); dir != "" {
		t.Run("pack", func(t *testing.T) {
			eng, err := datapack.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			run(t, eng.Lex.(*lexicon.Compact))
		})
	}
}

func TestDamagedLexicon(t *testing.T) {
	good := fixture(t).Encode()
	path := filepath.Join(t.TempDir(), "lexicon.bin")
	reject := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		out, err := driver(t, "lookup", path).CombinedOutput()
		if err != nil || string(out) != "invalid\n" {
			t.Fatalf("%v: %s", err, out)
		}
	}
	reject(nil)
	reject(good[:len(good)-1])
	bad := bytes.Clone(good)
	bad[20] ^= 1
	reject(bad)
	// 讓損毀的內容通過 CRC，確定各欄的邊界檢查真的有執行。
	le := binary.LittleEndian
	mutate := func(off, width int) {
		t.Helper()
		b := bytes.Clone(good)
		for i := range width {
			b[off+i] = 0xff
		}
		le.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
		reject(b)
	}
	mutate(0, 1)
	mutate(8, 4)
	at := 12
	for i, width := range []int{1, 2, 4, 4, 2, 1, 1, 4, 1, 4} {
		mutate(at, 4)
		n := int(le.Uint32(good[at:]))
		at += 4
		switch i {
		case 0:
			mutate(at+n-1, 1) // 音節分隔
		case 1, 2, 3, 4, 5, 7, 9:
			mutate(at, width)
		}
		at += n * width
	}
}
