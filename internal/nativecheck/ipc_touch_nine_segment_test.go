//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func segSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.NineSegment, ipcNineSegment)
}

// keysOf 是讀音在三星式九宮格上的鍵（groups 的號碼）。
func keysOf(reading string) []int {
	var out []int
	for _, y := range zhuyin.ParseReading(reading) {
		for _, r := range string(y.Base()) {
			for k := 1; k < len(groups); k++ {
				if strings.ContainsRune(groups[k], r) {
					out = append(out, k)
				}
			}
		}
	}
	return out
}

// segs 是外殼收到的切法，每個音節標出鍵數、錨點和是否固定。
func segs(s *sessionBox) string {
	var b []string
	for _, g := range s.last.NineSegments {
		t := fmt.Sprint(g.Keys)
		if g.Anchor {
			t += "'"
		}
		if g.Fixed {
			t += "*"
		}
		b = append(b, t)
	}
	return strings.Join(b, " ")
}

func TestNineSegmentSplitsWithoutToneKey(t *testing.T) {
	s := segSession(t)
	var snap proto.Snapshot
	for _, k := range keysOf("ㄋㄧ ㄏㄠ") {
		snap = press(s, k)
		if !snap.Handled || snap.Text() == "" {
			t.Fatalf("key %d: %+v", k, snap)
		}
	}
	if snap.Text() != "你好" || segs(s) != "2 2" {
		t.Fatalf("got %q, segments %s", snap.Text(), segs(s))
	}
	// 打字途中尾端可以是還沒打完的音節：只按了 ㄋ 那顆鍵也顯示得出字。
	s = segSession(t)
	if got := press(s, 7).Text(); got == "" {
		t.Fatal("one key shows nothing")
	}
	if len(s.last.NineSegments) != 1 || !s.last.NineSegments[0].Partial {
		t.Fatal("a lone ㄇㄋㄜㄝ key should be an unfinished syllable")
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got == "" {
		t.Fatal("commit sends nothing")
	}
}

// 聲調鍵是錨點：音節在那裡結束。前面的鍵要整串切得成完整音節才收：三星式每顆鍵都有能自己成音節的韻母，
// 只有長按選的單一聲母（ㄅ）這種鍵切不成。7 2 之後按聲調鍵、再按 8 8：切成 你｜好。
func TestNineSegmentAnchor(t *testing.T) {
	s := segSession(t)
	press(s, 7)
	s.send(proto.Request{Type: proto.Symbol, Group: "ㄅ"})
	if snap := press(s, 0); snap.Handled {
		t.Fatalf("anchor after ㄇㄋㄜㄝ＋ㄅ accepted: %s", segs(s))
	}
	s = segSession(t)
	snap := press(s, 7, 2, 0, 8, 8)
	if snap.Text() != "你好" || segs(s) != "2' 2" {
		t.Fatalf("got %q %s", snap.Text(), segs(s))
	}
	// 指定三聲：第一個音節是 ㄋㄧˇ／ㄇㄧˇ 那些三聲的讀音。
	s = segSession(t)
	press(s, 7, 2)
	s.send(proto.Request{Type: proto.Symbol, Group: "ˇ"})
	if len(s.last.NineSegments) != 1 || !strings.HasSuffix(s.last.NineSegments[0].Reading, "ˇ") {
		t.Fatalf("tone %v", s.last.NineSegments)
	}
}

// 每個音節都按聲調鍵（關閉時的打法）：兩個聲調鍵之間的 ㄕㄢ 組得成一個音節，就是一個音節，不會切成 ㄕ＋ㄓ
// 兩個單一注音的音節。不按聲調鍵時照解碼切。
func TestNineSegmentToneKeyBetweenAnchorsIsOneSyllable(t *testing.T) {
	s := segSession(t)
	press(s, keysOf("ㄒㄧ")...)
	press(s, 0)
	press(s, keysOf("ㄕㄢ")...)
	press(s, 0)
	if got := segs(s); got != "2' 2'" {
		t.Fatalf("segments %s", got)
	}
	// 中間不按：ㄒㄧㄕㄢ 四顆鍵由解碼切，左欄照樣可以改成別的鍵數。
	s = segSession(t)
	snap := press(s, keysOf("ㄒㄧ ㄕㄢ")...)
	if r := snap.NineReadings; r == nil || len(r.Keys) == 0 {
		t.Fatalf("side column %+v", r)
	}
}

// 退格一次刪一顆鍵；後面按了聲調鍵時先刪聲調鍵。
func TestNineSegmentBackspaceByKey(t *testing.T) {
	s := segSession(t)
	press(s, 7, 2, 0, 8, 8)
	for _, want := range []string{"2' 1", "2'", "2", "1", ""} {
		s.send(proto.Request{Type: proto.Backspace})
		if got := segs(s); got != want {
			t.Fatalf("after backspace %q, want %q", got, want)
		}
	}
	if snap := s.send(proto.Request{Type: proto.Backspace}); snap.Handled {
		t.Fatal("backspace with nothing composing is handled")
	}
}

// 左欄：列從左邊數來第一個還沒固定的音節，可以選不同鍵數的拼法；選了就固定，後面的鍵重新切。
func TestNineSegmentChangeCutFromSideColumn(t *testing.T) {
	s := segSession(t)
	snap := press(s, keysOf("ㄒㄧㄢ")...)
	if snap.Text() != "先" || segs(s) != "3" {
		t.Fatalf("got %q %s", snap.Text(), segs(s))
	}
	r := snap.NineReadings
	if r == nil || r.At != 0 || !slices.Contains(r.Readings, "ㄒㄧ") || r.Current < 0 || r.Current >= len(r.Readings) || r.Readings[r.Current] != "ㄒㄧㄢ" {
		t.Fatalf("side column %+v", r)
	}
	snap = s.send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄒㄧ", Length: 2})
	if snap.Text() != "西安" || segs(s) != "2* 1" || len(snap.Notices) > 0 {
		t.Fatalf("after picking ㄒㄧ: %q %s %v", snap.Text(), segs(s), snap.Notices)
	}
	// 左欄移到下一個還沒固定的音節（ㄢ）。
	if r := snap.NineReadings; r == nil || r.At != 1 {
		t.Fatalf("side column moved to %+v", r)
	}
	// 拼法跟鍵數對不上：不改。
	if snap = s.send(proto.Request{Type: proto.NineReading, To: 1, Word: "ㄒㄧ", Length: 1}); len(snap.Notices) == 0 || segs(s) != "2* 1" {
		t.Fatalf("mismatch accepted: %s %v", segs(s), snap.Notices)
	}
	// 全部固定時沒有左欄。
	if snap = s.send(proto.Request{Type: proto.NineReading, To: 1, Word: "ㄢ"}); snap.NineReadings != nil || segs(s) != "2* 1*" {
		t.Fatalf("all fixed: %s %+v", segs(s), snap.NineReadings)
	}
}

// 候選列得到不同切法的詞；選了就照那個詞的讀音切開、固定，後面再打的鍵不會把它切開。
func TestNineSegmentSelectFixesCut(t *testing.T) {
	s := segSession(t)
	press(s, keysOf("ㄒㄧㄢ")...)
	snap := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil {
		t.Fatal("no candidates for ㄒㄧㄢ")
	}
	id := -1
	for _, it := range snap.Candidates.Items {
		if it.Text == "西安" {
			id = it.ID
		}
	}
	if id < 0 {
		t.Fatalf("candidates %+v lack 西安", snap.Candidates.Items)
	}
	snap = s.send(proto.Request{Type: proto.Select, Index: id})
	if snap.Text() != "西安" || segs(s) != "2* 1*" {
		t.Fatalf("after select: %q %s", snap.Text(), segs(s))
	}
	snap = press(s, keysOf("ㄕ")...)
	if !strings.HasPrefix(snap.Text(), "西安") || !strings.HasPrefix(segs(s), "2* 1*") {
		t.Fatalf("after another key: %q %s", snap.Text(), segs(s))
	}
	// fix 也一樣：從句首固定「西安」（兩個字放進目前一個音節的三顆鍵）。
	s = segSession(t)
	press(s, keysOf("ㄒㄧㄢ")...)
	snap = s.send(proto.Request{Type: proto.Fix, To: 0, Length: 1, Word: "西安"})
	if snap.Text() != "西安" || segs(s) != "2* 1*" || len(snap.Notices) > 0 {
		t.Fatalf("after fix: %q %s %v", snap.Text(), segs(s), snap.Notices)
	}
	// 放不進的詞：什麼都不改。
	if snap = s.send(proto.Request{Type: proto.Fix, To: 0, Length: 2, Word: "你好"}); len(snap.Notices) == 0 || snap.Text() != "西安" {
		t.Fatalf("bad fix: %q %v", snap.Text(), snap.Notices)
	}
}

// 游標移到 run 中間時，游標是切點：打的鍵接在游標處，不會跟後面的鍵合成一個音節。
func TestNineSegmentTypesAtCursor(t *testing.T) {
	s := segSession(t)
	press(s, keysOf("ㄋㄧ ㄏㄠ")...)
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	press(s, keysOf("ㄏㄠ")...)
	if got := segs(s); got != "2 2 2" || s.last.Cursor.Rune != 2 {
		t.Fatalf("segments %s cursor %d", got, s.last.Cursor.Rune)
	}
	var keys []string
	for i, g := range s.last.NineSegments {
		if g.At != i || g.Key != len(keys) {
			t.Fatalf("segment %d: %+v", i, g)
		}
		for _, k := range keysOf(g.Reading) {
			keys = append(keys, groups[k])
		}
	}
	want := []string{groups[7], groups[2], groups[8], groups[8], groups[8], groups[8]}
	if !slices.Equal(keys, want) {
		t.Fatalf("keys %v", keys)
	}
}

// 游標在一串鍵中間時打一顆自己組不成音節的鍵（長按選的 ㄈ）：游標前那幾顆鍵同尾端，展開成以它開頭的音節，
// 其他音節的切法不動，組字照樣解得出字（之前整段解不出，所有鍵退回貪婪切法，畫面變成一串注音）。
func TestNineSegmentUnfinishedKeyAtCursor(t *testing.T) {
	for _, req := range []proto.Request{{Type: proto.Symbol, Group: "ㄈ"}, {Type: proto.Symbol, Symbol: "ㄈ"}} {
		s := segSession(t)
		snap := press(s, keysOf("ㄒㄧ ㄢ ㄋㄧ ㄏㄠ")...)
		if snap.Text() != "先你好" || segs(s) != "3 2 2" {
			t.Fatalf("got %q %s", snap.Text(), segs(s))
		}
		s.send(proto.Request{Type: proto.Cursor, To: 1})
		snap = s.send(req)
		if got := segs(s); got != "3 1 2 2" || s.last.Cursor.Rune != 2 {
			t.Fatalf("%+v: segments %s cursor %d", req, got, s.last.Cursor.Rune)
		}
		if text := snap.Text(); !strings.HasPrefix(text, "先") || !strings.HasSuffix(text, "你好") || strings.ContainsAny(text, "ㄈㄒㄋㄏ") {
			t.Fatalf("%+v: text %q", req, text)
		}
		if g := snap.NineSegments[1]; !g.Partial || g.Reading != "ㄈ" {
			t.Fatalf("%+v: segment %+v", req, g)
		}
	}
}

// 快照：nine_segments 依序列出每個九宮格音節的位置、第幾顆鍵起、佔幾顆、讀音（不是空字串；還沒打完時是開頭拼法並標
// partial）、錨點與固定；左欄另帶第一顆鍵的位置與每一項的鍵數。沒開自動切字時沒有 nine_segments，左欄也沒有新欄位。
func TestNineSegmentSnapshot(t *testing.T) {
	s := segSession(t)
	press(s, 7, 2, 0)
	snap := s.send(proto.Request{Type: proto.Symbol, Group: "ㄋ"}) // 長按選的單一聲母：一定還沒打完
	r := snap.NineReadings
	if r == nil || r.At != 0 || r.Key != 0 || len(r.Keys) != len(r.Readings) || r.Current < 0 || r.Current >= len(r.Readings) {
		t.Fatalf("side column %+v", r)
	}
	reading := r.Readings[r.Current]
	want := []proto.NineSegment{
		{At: 0, Key: 0, Keys: 2, Reading: reading, Anchor: true},
		{At: 1, Key: 2, Keys: 1, Reading: "ㄋ", Partial: true},
	}
	if !reflect.DeepEqual(snap.NineSegments, want) {
		t.Fatalf("segments %+v", snap.NineSegments)
	}
	data, _ := json.Marshal(snap)
	for _, field := range []string{`"nine_segments":[{"at":0,"key":0,"keys":2,`, `"anchor":true,"fixed":false}`, `"partial":true`, `"keys":[`} {
		if !strings.Contains(string(data), field) {
			t.Fatalf("json lacks %s: %s", field, data)
		}
	}
	snap = s.send(proto.Request{Type: proto.NineReading, To: 0, Word: reading, Length: 2})
	if len(snap.NineSegments) != 2 || !snap.NineSegments[0].Fixed || !snap.NineSegments[0].Anchor {
		t.Fatalf("fixed segments %+v", snap.NineSegments)
	}
	if r := snap.NineReadings; r == nil || r.At != 1 || r.Key != 2 || !r.Pending || len(r.Readings) == 0 || r.Readings[0] != "ㄋ" {
		t.Fatalf("side column after fixing %+v", r)
	}
	s = nineSession(t)
	snap = press(s, 7, 2, 0)
	data, _ = json.Marshal(snap)
	if snap.NineSegments != nil || strings.Contains(string(data), "nine_segments") || strings.Contains(string(data), `"keys"`) || strings.Contains(string(data), `"key"`) {
		t.Fatalf("off: %s", data)
	}
}

// 手機打字時候選列一直開著（外殼每鍵要一次 candidates）：按下一顆鍵時候選關掉、照常重新切，外殼再要一次候選。
func TestNineSegmentKeyWithCandidatesOpen(t *testing.T) {
	s := segSession(t)
	press(s, keysOf("ㄋㄧ")...)
	if snap := s.send(proto.Request{Type: proto.Candidates}); snap.Candidates == nil {
		t.Fatal("no candidates")
	}
	snap := press(s, keysOf("ㄏㄠ")...)
	if snap.Text() != "你好" || segs(s) != "2 2" || snap.Candidates != nil {
		t.Fatalf("got %q %s %+v", snap.Text(), segs(s), snap.Candidates)
	}
	snap = s.send(proto.Request{Type: proto.Candidates})
	if snap.Candidates == nil || snap.Candidates.Start+snap.Candidates.Length > 2 {
		t.Fatalf("candidates %+v", snap.Candidates)
	}
}

// 游標前那顆組不成音節的鍵在按鍵圖上一律展開（不只在游標切點）：候選列得到畫面上的字、fix 得了；游標移開之後
// 整段照樣解得出來，再打的鍵照常重新切，不走解不出時的退路。展開只限那一顆鍵，前一個音節不會被切開。
func TestNineSegmentUnfinishedKeyEverywhere(t *testing.T) {
	s := segSession(t)
	press(s, keysOf("ㄒㄧ ㄢ ㄋㄧ ㄏㄠ")...)
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	snap := s.send(proto.Request{Type: proto.Symbol, Group: "ㄈ"})
	if snap.Text() != "先粉你好" || segs(s) != "3 1 2 2" {
		t.Fatalf("got %q %s", snap.Text(), segs(s))
	}
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	snap = s.send(proto.Request{Type: proto.Candidates, Length: 1})
	listed := false
	for _, it := range snap.Candidates.Items {
		listed = listed || it.Text == "粉"
	}
	if !listed {
		t.Fatalf("candidates %+v lack 粉", snap.Candidates.Items)
	}
	s.send(proto.Request{Type: proto.Close})
	if snap = s.send(proto.Request{Type: proto.Fix, To: 1, Length: 1, Word: "粉"}); len(snap.Notices) > 0 || snap.Text() != "先粉你好" {
		t.Fatalf("fix 粉: %q %v", snap.Text(), snap.Notices)
	}
	// 游標移到最後：按鍵圖解得出路徑，接著打的鍵照常切。
	s = segSession(t)
	press(s, keysOf("ㄒㄧ ㄢ ㄋㄧ ㄏㄠ")...)
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.send(proto.Request{Type: proto.Symbol, Group: "ㄈ"})
	snap = s.send(proto.Request{Type: proto.Key, Key: proto.KeyEnd})
	if snap.Text() != "先粉你好" || segs(s) != "3 1 2 2" {
		t.Fatal("key graph has no path after the caret moved away")
	}
	snap = press(s, keysOf("ㄕ")...)
	if !strings.HasPrefix(snap.Text(), "先粉你好") || segs(s) != "3 1 2 2 1" {
		t.Fatalf("after another key: %q %s", snap.Text(), segs(s))
	}
}
