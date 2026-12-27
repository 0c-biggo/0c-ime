//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 忘記的字根打 *：馬上列出符合的字，再打字根跟著更新，空白送反白的字，送出後才提示字根。
func TestWildcardFindsForgottenRoots(t *testing.T) {
	for _, kind := range []string{"cangjie", "table"} {
		t.Run(kind, func(t *testing.T) {
			s := guessSession(t, kind, 0)
			list := func(key string, want ...string) {
				t.Helper()
				snap := s.key(key)
				if got := itemTexts(snap); !snap.Handled || snap.Commit != "" || !slices.Equal(got, want) {
					t.Errorf("按 %s 後列出 %q、送出 %q，應列出 %q", key, got, snap.Commit, want)
				}
				if snap.Candidates != nil && slices.ContainsFunc(snap.Candidates.Items, func(i proto.CandidateItem) bool { return i.Note != "" }) {
					t.Errorf("候選旁標了字根：%+v", snap.Candidates.Items)
				}
			}
			rare := []string{"齉"}[:map[string]int{"cangjie": 1}[kind]]
			s.key("v")
			list("*", append([]string{"她", "好", "妤"}, rare...)...)
			list("d", "她", "好")
			list("Backspace", append([]string{"她", "好", "妤"}, rare...)...)
			list("n", "妤")
			s.press("Backspace")
			s.key("d")
			hint := map[string]string{"cangjie": "好 女弓木 VND", "table": "好 VND"}[kind]
			snap := s.key("2")
			if snap.Commit != "好" || !slices.Equal(snap.Notices, []string{hint}) || s.composing() {
				t.Errorf("選「好」後送出 %q、提示 %q，應提示 %q", snap.Commit, snap.Notices, hint)
			}
			// 下一個字不再提示。
			s.typeKeys("onf")
			if snap := s.key(" "); snap.Commit != "你" || len(snap.Notices) != 0 {
				t.Errorf("送出 %q、提示 %q", snap.Commit, snap.Notices)
			}
			// 依前文排序，與猜測相同。
			s.confirm()
			s.typeKeys("v*d")
			s.wantCommit(" ", "好")
			// * 代表零到多碼，數字鍵盤的也一樣。
			s.typeKeys("vn")
			list("KP*", append([]string{"好", "妤"}, rare...)...)
			s.typeKeys("d")
			s.wantCommit(proto.KeyEnter, "好")
			s.typeKeys("vnd")
			list("*", "好")
			s.send(proto.Request{Type: proto.Select, Index: 0})
			if s.last.Commit != "好" || len(s.last.Notices) != 1 {
				t.Errorf("滑鼠選字送出 %q、提示 %q", s.last.Commit, s.last.Notices)
			}
			// 第二個 * 不收；標點不能悄悄送出還沒確認的字。
			s.typeKeys("v*")
			for _, k := range []string{"*", "KP*", ".", "Tab"} {
				if snap := s.key(k); snap.Commit != "" || !strings.HasSuffix(snap.Text(), "*") || strings.Count(snap.Text(), "*") != 1 {
					t.Errorf("按 %s 後組字 %q、送出 %q", k, snap.Text(), snap.Commit)
				}
			}
			// 沒有符合的字：不另外猜，碼留著可以改。
			s.typeKeys("q")
			if snap := s.key(" "); snap.Candidates != nil || snap.Commit != "" || !snap.Bell || !s.composing() {
				t.Errorf("沒有符合的字時按空白：%+v", snap)
			}
			s.press("Backspace")
			if got := itemTexts(s.last); !slices.Contains(got, "她") {
				t.Errorf("退格後列出 %q", got)
			}
			for s.composing() {
				s.press("Escape")
			}
			// 還沒打字根時照舊打星號。
			if snap := s.key("*"); snap.Candidates != nil || s.composing() {
				t.Errorf("單獨按 *：%+v", snap)
			}
		})
	}
}

func TestWildcardLimits(t *testing.T) {
	s := guessSession(t, "cangjie", 0)
	// 連同 * 最多五碼。
	s.typeKeys("yrhh*")
	if got := itemTexts(s.last); !slices.Equal(got, []string{"謝"}) {
		t.Errorf("yrhh* 列出 %q", got)
	}
	if snap := s.key("i"); !snap.Bell || strings.Count(snap.Text(), "竹") != 2 {
		t.Errorf("第六碼 %+v", snap)
	}
	s.press("Escape")
	s.typeKeys("yrhhi")
	if snap := s.key("*"); !snap.Bell || snap.Commit != "" || strings.Contains(snap.Text(), "*") {
		t.Errorf("滿碼後按 *：組字 %q、送出 %q", snap.Text(), snap.Commit)
	}
	s.press("Escape")
	// * 前後的碼不能重疊：「日」是 a，不是 a*a。
	if snap := s.typeKeys("a*a"); snap.Candidates != nil {
		t.Errorf("a*a 列出 %q", itemTexts(snap))
	}
	s.press("Escape")
	// 有漢字就不列符號，再常用也一樣。
	if got := itemTexts(s.typeKeys("yr*")); !slices.Equal(got, []string{"謝", "〇"}) {
		t.Errorf("yr* 列出 %q", got)
	}
	s.press("Escape")
	s.typeKeys("z*")
	s.wantCommit(" ", "。")
	// 離開輸入框時照沒打完的碼處理。
	s.typeKeys("q*")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "q*" || s.composing() || len(snap.Notices) != 0 {
		t.Errorf("離開輸入框時送出 %q、提示 %q", snap.Commit, snap.Notices)
	}
	// 輸出簡體時，提示和送出的字一致。
	s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	s.typeKeys("y*i")
	if snap := s.key(" "); snap.Commit != "谢" || !slices.Equal(snap.Notices, []string{"谢 卜口竹竹戈 YRHHI"}) {
		t.Errorf("送出 %q、提示 %q", snap.Commit, snap.Notices)
	}
}

// 最多列五十個，先列最常用的。多個碼符合時提示最短的。
func TestWildcardListsTheMostLikely(t *testing.T) {
	spec := defaultTable()
	spec.rows = []string{"abcd 好", "ad 好", "acd 好"}
	for i := range 60 {
		spec.rows = append(spec.rows, fmt.Sprintf("a%c%c %c", 'a'+i/26, 'a'+i%26, rune(0x5000+i)))
	}
	s := tableSession(t, "table", "0c", 0, spec)
	snap := s.typeKeys("a*")
	if snap.Candidates == nil || snap.Candidates.Pages != 5 || snap.Candidates.Items[0].Text != "好" {
		t.Fatalf("候選 %+v", snap.Candidates)
	}
	if snap := s.key(" "); !slices.Equal(snap.Notices, []string{"好 ＡD AD"}) {
		t.Errorf("提示 %q", snap.Notices)
	}
}

// 碼表自己用到 * 時照碼表。
func TestWildcardLeavesTablesUsingStar(t *testing.T) {
	spec := defaultTable()
	spec.keys += "*"
	spec.rows = append(slices.Clone(spec.rows), "a* 界")
	s := tableSession(t, "table", "0c", 0, spec)
	if got := itemTexts(s.typeKeys("a*")); !slices.Equal(got, []string{"界"}) {
		t.Errorf("a* 列出 %q", got)
	}
}

// 又是字根又是選字鍵的，還有符合的字就當字根。
func TestWildcardRootsBeforeSelectionKeys(t *testing.T) {
	spec := defaultTable()
	spec.keys, spec.selection = "12abc", "123"
	spec.rows = []string{"ab1 好", "acc 她", "acb 朋", "bbbb 你"}
	s := tableSession(t, "table", "0c", 0, spec)
	if got := itemTexts(s.typeKeys("a*1")); !slices.Equal(got, []string{"好"}) {
		t.Errorf("a*1 列出 %q", got)
	}
	s.wantCommit(" ", "好")
	want := itemTexts(s.typeKeys("ac*"))
	if len(want) != 2 {
		t.Fatalf("ac* 列出 %q", want)
	}
	s.wantCommit("2", want[1])
}

// 行列、大易列出後直接按選字鍵，不必先按空白。
func TestWildcardInBuiltinTables(t *testing.T) {
	for _, preset := range quickPresets {
		s := builtinSession(t, "array", preset, 0)
		s.typeKeys("ca*")
		words := itemTexts(s.last)
		s.wantMenu("3v1-*", strings.Join(words, ""), "1234567890", 0)
		s.wantCommit("2", words[1])
		s.typeKeys("ca*")
		s.wantCommit(" ", words[0])
		// w2 是符號，查字時數字一律選字。
		words = itemTexts(s.typeKeys("w*"))
		s.wantCommit("2", words[1])
		if snap := s.typeKeys("caf*"); !slices.Contains(itemTexts(snap), "汙") {
			t.Errorf("%s caf* 列出 %q", preset, itemTexts(snap))
		}
		s.press("Escape")

		s = builtinSession(t, "dayi", preset, 0)
		s.typeKeys("fm*")
		words = itemTexts(s.last)
		s.wantMenu("土雨*", strings.Join(words, ""), "␣'[]-\\^&*(", 0)
		s.wantCommit("[", words[2])
		// 列出後的 * 是第九個選字鍵，數字鍵盤的不是。
		s.typeKeys("fm*")
		if snap := s.key("KP*"); snap.Commit != "" || snap.Text() != "土雨*" {
			t.Errorf("%s 組字 %q、送出 %q", preset, snap.Text(), snap.Commit)
		}
		s.wantCommit("*", words[8])
		s.typeKeys("f*x")
		if got := itemTexts(s.last); !slices.Contains(got, "嗀") || slices.Contains(got, "比") {
			t.Errorf("%s f*x 列出 %q", preset, got)
		}
		s.press("Escape")
		// = 後面是符號碼。
		if got := itemTexts(s.typeKeys("=*")); len(got) == 0 || got[0] != "＊" {
			t.Errorf("%s =* 列出 %q", preset, got)
		}
	}
}

func TestWildcardSurvivesRandomKeys(t *testing.T) {
	keys := append(strings.Fields("1 2 9 KP1 KP* KP* Left Right Home End Down Up PageDown PageUp Backspace Delete Escape Enter Tab ShiftSpace , A ` ="), " ", " ", "*", "*", "*", "*", "*", "*")
	for i, kind := range []string{"cangjie", "table", "lingmi"} {
		t.Run(kind, func(t *testing.T) {
			s := guessSession(t, kind, 0)
			r := rand.New(rand.NewPCG(5, uint64(i)))
			for range 4000 {
				switch x := r.IntN(100); {
				case x < 50:
					s.key(string("vndpabqzxyrhi"[r.IntN(13)]))
				case x < 94:
					s.key(keys[r.IntN(len(keys))])
				case x < 96:
					s.confirm()
				case x < 97:
					s.send(proto.Request{Type: proto.Select, Index: r.IntN(3)})
				case x < 98:
					s.send(proto.Request{Type: proto.Commit})
				default:
					s.send(proto.Request{Type: proto.Toggle})
				}
			}
			s.send(proto.Request{Type: proto.Cancel})
			s.send(proto.Request{Type: proto.Mode})
			s.typeKeys("vnd")
			s.wantCommit(" ", "好")
		})
	}
}
