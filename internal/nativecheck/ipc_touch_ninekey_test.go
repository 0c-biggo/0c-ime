//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func nineSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.Nine, 0)
}

// press 按九宮格的鍵，0 是聲調鍵（聲調未指定）。
func press(s *sessionBox, keys ...int) proto.Snapshot {
	for _, k := range keys {
		s.send(proto.Request{Type: proto.Symbol, Group: groups[k]})
	}
	return s.last
}

func TestNineKeyTypesASyllable(t *testing.T) {
	s := nineSession(t)
	snap := press(s, 7, 2, 0) // ㄇㄋㄜㄝ＋ㄍㄐㄞㄧ＋聲調鍵：ㄋㄧ／ㄇㄧ／ㄇㄞ／ㄋㄞ
	if snap.Text() != "你" {
		t.Fatalf("got %q", snap.Text())
	}
	r := snap.NineReadings
	if r == nil || r.At != 0 || r.Pending || r.Current != 0 || !slices.Equal(r.Readings, []string{"ㄋㄧ", "ㄇㄧ", "ㄇㄞ", "ㄋㄞ"}) {
		t.Fatalf("nine readings %+v", r)
	}
	// 候選列得到每個讀音的字，都是打的音：不標修正、沒有近音附註。
	snap = s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil {
		t.Fatal("no candidates for 7 2 0")
	}
	var got []string
	for _, it := range snap.Candidates.Items {
		got = append(got, it.Text)
		if it.Label == proto.CandidateCorrected || it.Note != "" {
			t.Fatalf("candidate %+v marked", it)
		}
	}
	for _, w := range []string{"你", "泥", "米", "買", "咪", "妮", "奶"} {
		if !slices.Contains(got, w) {
			t.Fatalf("candidates %v lack %s", got, w)
		}
	}
}

func TestNineKeyTones(t *testing.T) {
	for _, c := range []struct {
		name, tone string
		group      bool
		want       string
	}{
		{"聲調鍵：未指定", groups[0], true, "你"},
		{"指定二聲", "ˊ", false, "泥"},
		{"指定三聲（只有一個聲調的鍵）", "ˇ", true, "你"},
		{"空白：一聲", "ˉ", false, "咪"}, // 一聲只有 咪 ㄇㄧ、妮 ㄋㄧ
	} {
		s := nineSession(t)
		press(s, 7, 2)
		req := proto.Request{Type: proto.Symbol, Symbol: c.tone}
		if c.group {
			req = proto.Request{Type: proto.Symbol, Group: c.tone}
		}
		snap := s.send(req)
		if snap.Text() != c.want || !snap.Handled {
			t.Fatalf("%s: %q handled=%v", c.name, snap.Text(), snap.Handled)
		}
	}
	// 一聲時列的讀音也是一聲：ㄇㄧ、ㄋㄧ 排前面（有字），沒有一聲字的排後面。
	s := nineSession(t)
	press(s, 7, 2)
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ˉ"})
	if got := s.last.NineReadings; got == nil || len(got.Readings) < 2 || got.Readings[0] != "ㄇㄧ" || got.Readings[1] != "ㄋㄧ" {
		t.Fatalf("tone 1 readings %v", got)
	}
	// 沒有九宮格的鍵時聲調鍵落單：不收。
	s = nineSession(t)
	if snap := s.send(proto.Request{Type: proto.Symbol, Group: groups[0]}); snap.Handled || snap.Text() != "" {
		t.Fatalf("lone tone key %+v", snap)
	}
}

func TestNineKeyBackspace(t *testing.T) {
	s := nineSession(t)
	press(s, 7, 2)
	snap := s.send(proto.Request{Type: proto.Backspace})
	if r := snap.NineReadings; snap.Text() != "ㄋ" || r == nil || !r.Pending || len(r.Readings) == 0 || r.Readings[0] != "ㄋ" {
		t.Fatalf("one key left: %q %+v", snap.Text(), r)
	}
	snap = s.send(proto.Request{Type: proto.Backspace})
	if snap.Text() != "" || s.composing() {
		t.Fatalf("all keys gone: %q", snap.Text())
	}
	if snap = s.send(proto.Request{Type: proto.Backspace}); snap.Handled {
		t.Fatal("backspace with nothing composing is handled")
	}
	// 完成之後同一般音節：一次刪掉整個音節，讀音一起拿掉。
	press(s, 7, 2, 0, 8, 8, 0)
	snap = s.send(proto.Request{Type: proto.Backspace})
	if snap.Text() != "你" || snap.NineReadings == nil || snap.NineReadings.At != 0 {
		t.Fatalf("after deleting 好: %q nine=%v", snap.Text(), snap.NineReadings)
	}
	snap = s.send(proto.Request{Type: proto.Backspace})
	if snap.Text() != "" || snap.NineReadings != nil {
		t.Fatalf("after deleting 你: %q nine=%v", snap.Text(), snap.NineReadings)
	}
}

func TestNineKeyFixReading(t *testing.T) {
	s := nineSession(t)
	press(s, 7, 2, 0)
	snap := s.send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄉㄚ"})
	if len(snap.Notices) == 0 || snap.Text() != "你" {
		t.Fatalf("unknown reading changed something: %+v", snap)
	}
	snap = s.send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄇㄧ"})
	if snap.Text() != "米" || snap.NineReadings != nil {
		t.Fatalf("fixed: %q %+v", snap.Text(), snap.NineReadings)
	}
	// 固定之後是一般的沒打聲調音節：接 ㄏㄠ 也不會變回 你好。
	if got := press(s, 8, 8, 0).Text(); got != "米好" {
		t.Fatalf("after fixing: %q", got)
	}

	// 還沒按聲調鍵時固定那串鍵的拼法。
	s = nineSession(t)
	press(s, 7, 2)
	snap = s.send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄋㄞ"})
	if snap.Text() != "ㄋㄞ" || snap.NineReadings == nil || !snap.NineReadings.Pending || !slices.Equal(snap.NineReadings.Readings, []string{"ㄋㄞ"}) {
		t.Fatalf("pending fixed: %q %v", snap.Text(), snap.NineReadings)
	}
	if got := press(s, 0).Text(); got != "奶" {
		t.Fatalf("pending fixed then tone: %q", got)
	}
}

func TestNineKeyFixWordOnAnotherReading(t *testing.T) {
	// 觸控從清單點詞（fix）：九宮格的其他讀音也是打的音，放得進。
	s := nineSession(t)
	press(s, 7, 2, 0)
	snap := s.send(proto.Request{Type: proto.Fix, To: 0, Length: 1, Word: "買"})
	if snap.Text() != "買" || len(snap.Notices) > 0 {
		t.Fatalf("fix: %q %v", snap.Text(), snap.Notices)
	}
	if r := snap.NineReadings; r == nil || r.Current < 0 || r.Current >= len(r.Readings) || r.Readings[r.Current] != "ㄇㄞ" {
		t.Fatalf("readings %+v", r)
	}
}

func TestNineKeyIgnoresKeysThatCannotStartASyllable(t *testing.T) {
	s := nineSession(t)
	before := press(s, 7, 2, 3) // ㄋㄧㄢ
	after := press(s, 1)        // 第四個注音：組不成任何音節開頭
	if after.Handled || before.Text() != after.Text() || !reflect.DeepEqual(before.NineReadings, after.NineReadings) {
		t.Fatalf("ignored key: %+v", after)
	}
}

func TestNineKeyLongPressSymbolIsAKey(t *testing.T) {
	// 已有九宮格的鍵時，長按選的單一注音是只有它的一顆鍵。
	s := nineSession(t)
	press(s, 7)
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄞ"})
	if got := press(s, 0).Text(); got != "買" {
		t.Fatalf("got %q", got)
	}
}

// 被忽略的鍵（接不上任何音節開頭）與收不成音節的聲調鍵回 handled=false：外殼照 handled 記每一步，
// 不然退格會跟核心的鍵對不上（APP 的 code review 實測過：已刪的注音又跑回來）。
func TestNineKeyIgnoredKeyIsNotHandled(t *testing.T) {
	s := nineSession(t)
	press(s, 7, 2) // ㄇㄋㄜㄝ＋ㄍㄐㄞㄧ
	before := s.last
	for range 3 {
		if snap := s.send(proto.Request{Type: proto.Symbol, Group: groups[1]}); snap.Handled {
			t.Fatal("a key that starts no syllable was handled")
		}
	}
	if after := s.last; after.Text() != before.Text() || !reflect.DeepEqual(before.NineReadings, after.NineReadings) {
		t.Fatalf("ignored keys changed the composition: %q → %q, %+v", before.Text(), after.Text(), after.NineReadings)
	}
	// 只有聲母、組不成完整音節：聲調鍵不收。
	s = nineSession(t)
	s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄐ"})
	snap := s.send(proto.Request{Type: proto.Symbol, Group: groups[0]})
	if snap.Handled || snap.NineReadings == nil || !snap.NineReadings.Pending {
		t.Fatalf("tone key on ㄐ alone: handled %v, pending %v", snap.Handled, snap.NineReadings)
	}
	// 長按送的單一注音接不上也一樣。
	s = nineSession(t)
	press(s, 7, 2)
	if snap := s.send(proto.Request{Type: proto.Symbol, Symbol: "ㄅ"}); snap.Handled {
		t.Fatal("a held zhuyin that starts no syllable was handled")
	}
}

func TestNoGroupBehavesAsBefore(t *testing.T) {
	b, _ := json.Marshal(proto.Request{Type: proto.Symbol, Symbol: "ㄋ"})
	if strings.Contains(string(b), "group") || strings.Contains(string(b), "nine") {
		t.Fatalf("request %s", b)
	}
	s := nineSession(t)
	var snap proto.Snapshot
	for _, sym := range []string{"ㄋ", "ㄧ", "ˇ", "ㄏ", "ㄠ", "ˇ"} {
		snap = s.send(proto.Request{Type: proto.Symbol, Symbol: sym})
		if snap.NineReadings != nil {
			t.Fatalf("nine readings without group: %+v", snap.NineReadings)
		}
	}
	if snap.Text() != "你好" || len(snap.NineSegments) != 0 {
		t.Fatalf("got %q nine=%v", snap.Text(), snap.NineSegments)
	}
	if b, _ := json.Marshal(snap); strings.Contains(string(b), "nine") {
		t.Fatalf("snapshot %s", b)
	}
}
