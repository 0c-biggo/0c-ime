//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 既有例外與相鄰規則不變：句尾助詞聲調容錯、落單聲調鍵、近音、原本就解不出路徑時。
func TestSyllableLiteralKeepsExistingRules(t *testing.T) {
	s := openProbe(t, sessiontest.LiteralSyllables, "s\t0\t0")
	s.state("quiet")
	s.reading("ㄨㄛˇ")
	if snap := s.typeKeys("i7"); snap.Text() != "我喔" {
		t.Fatalf("ㄛ˙ 沒有字時仍改用一聲的語氣詞：%q", snap.Text())
	}
	if snap := s.key("6"); snap.Text() != "我喔" {
		t.Fatalf("剛用聲調鍵打完字，緊接的聲調鍵不留數字（#321）：%q", snap.Text())
	}
	s.key(proto.KeyLeft)
	s.key(proto.KeyRight)
	if snap := s.key("6"); snap.Text() != "我喔6" {
		t.Fatalf("注音暫存為空時聲調鍵照舊輸出數字：%q", snap.Text())
	}

	near := sendReadingProbe(t, true)
	near.reading("ㄕㄨㄥˋ")
	if len(near.Syls) != 1 || near.state("literals") != "0" {
		t.Fatalf("近音可成詞的音節照舊收成音節：%v", near.Syls)
	}
	c := near.key(proto.KeyDown).Candidates
	if c == nil {
		t.Fatal("近音沒有候選")
	}
	if item, ok := fzFind(c.Items, "送"); !ok || item.Note != "近音 ㄙㄨㄥˋ" {
		t.Fatalf("近音候選：%+v", c.Items)
	}

	// 原本就解不出路徑（保底顯示中）時照舊收進去，不改成原樣文字。
	s = openProbe(t, sessiontest.Basic, "s\t0\t0")
	s.state("quiet")
	s.reading("ㄇㄚˊ")
	s.reading("ㄈㄢˊ")
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	s.key(proto.KeyBackspace) // 剩下孤兒音節 ㄈㄢˊ，沒有路徑
	s.send(proto.Request{Type: proto.Cursor, To: 1})
	if snap := s.reading("ㄈㄢˊ"); s.state("literals") != "0" || len(s.Syls) != 2 || snap.Text() != "ㄈㄢˊㄈㄢˊ" {
		t.Fatalf("保底顯示中照舊收成音節：%v %q", s.Syls, snap.Text())
	}
}

// 提示開啟時，保底顯示中的音節仍可接著輸入，再補回前面的字組成詞。
func TestErrorHintAcceptsSyllablesAfterAnOrphan(t *testing.T) {
	for _, input := range []string{"keyboard", "symbol"} {
		t.Run(input, func(t *testing.T) {
			s := openProbe(t, sessiontest.Basic, "s\t0\t0")
			typeReading := s.reading
			if input == "symbol" {
				typeReading = s.symbols
			}
			typeReading("ㄇㄚˊ")
			typeReading("ㄈㄢˊ")
			s.send(proto.Request{Type: proto.Cursor, To: 1})
			s.key(proto.KeyBackspace)
			s.send(proto.Request{Type: proto.Cursor, To: 1})
			if snap := typeReading("ㄈㄢˊ"); snap.Bell || s.Pending != "" || len(s.Syls) != 2 || snap.Text() != "ㄈㄢˊㄈㄢˊ" {
				t.Fatalf("原本無解時應收下聲調：%v 暫存 %q，快照 %+v", s.Syls, s.Pending, snap)
			}
			s.send(proto.Request{Type: proto.Cursor, To: 0})
			typeReading("ㄇㄚˊ")
			s.send(proto.Request{Type: proto.Cursor, To: 2})
			if snap := typeReading("ㄇㄚˊ"); snap.Text() != "麻煩麻煩" {
				t.Fatalf("補回兩個詞頭：%v %q", s.Syls, snap.Text())
			}
		})
	}
}

// 觸控預覽會在試查用的輸入框先完成沒有字的 ㄍ。回來後查補全，原組字不能多出字面位置。
func TestPreviewPendingKeepsOriginalLiterals(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t134217732")
	s.state("quiet")
	s.symbols("ㄨㄛㄍ")
	if s.Pending != "ㄍ" || s.state("literals") != "0" {
		t.Fatalf("預覽前 %q 暫存 %q", s.last.Text(), s.Pending)
	}
	before := s.observedSnapshot(t, "view")
	s.preview(t)
	after := s.observedSnapshot(t, "view")
	if s.state("literals") != "0" || after.Text() != before.Text() || after.Suggestion != before.Suggestion || after.Cursor != before.Cursor {
		t.Fatalf("預覽前 %+v，預覽後 %+v", before, after)
	}
}
