package lm

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestDesktopIDs(t *testing.T) {
	for n := 0; n <= 9; n++ {
		uni := map[string]float64{"a": .1}
		bi := map[[2]string]float64{}
		for i := 0; i < n; i++ {
			w := string(rune('b' + i))
			uni[w] = .05
			bi[[2]string{"a", w}] = .01 * float64(i+1)
		}
		legacy, err := BuildCompact(uni, bi)
		if err != nil {
			t.Fatal(err)
		}
		raw := legacy.EncodeDesktop()
		packed, err := DecodeCompact(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !packed.packed || len(packed.right) != (18*n+7)/8 || !bytes.Equal(raw, packed.EncodeDesktop()) ||
			!bytes.Equal(legacy.q, packed.q) || !bytes.Equal(legacy.Encode()[8:12], []byte{2, 0, 0, 0}) {
			t.Fatalf("%d pairs: unexpected encoding", n)
		}
		for w := range uni {
			if legacy.Bi("a", w) != packed.Bi("a", w) {
				t.Fatalf("%d pairs: %s", n, w)
			}
		}
		if n%4 != 0 {
			packed.right[len(packed.right)-1] |= 0x80
			if _, err := DecodeCompact(packed.Encode()); err == nil {
				t.Fatal("accepted nonzero padding")
			}
		}
		if n > 0 {
			packed.right = packed.right[:len(packed.right)-1]
			if _, err := DecodeCompact(packed.Encode()); err == nil {
				t.Fatal("accepted short ID column")
			}
		}
	}
}

func TestDesktopIDLimit(t *testing.T) {
	// 每個起始位移都要保留最高兩個位元，包含詞表能表示的最後一個 ID。
	c := &Compact{uni: make([]float32, maxPackedWords), q: make([]byte, 4),
		right: []byte{0, 0, 1, 1, 0, 2, 2, 0, 3, 255, 255, 3}}
	raw := c.EncodeDesktop()
	if binary.LittleEndian.Uint32(raw[8:]) != packedVersion {
		t.Fatal("18-bit vocabulary not packed")
	}
	// 欄位本身的尾端接 q 的長度、四筆機率與 CRC。
	packed := Compact{packed: true, right: raw[len(raw)-21 : len(raw)-12]}
	for i, want := range []uint32{65536, 131073, 196610, 262143} {
		if packed.rightAt(i) != want {
			t.Fatalf("ID %d = %d", i, packed.rightAt(i))
		}
	}
	c.uni = append(c.uni, .01)
	if !bytes.Equal(c.EncodeDesktop(), c.Encode()) {
		t.Fatal("larger vocabulary must retain v2")
	}
}
