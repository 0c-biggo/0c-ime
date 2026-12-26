//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 單看字頻「她」最常用。「你」後面多半是「好」，「你明」後面是「朋」，「謝」後面也是「好」，句子常用「妤」開頭。「曰」常接在「你」後面，但打對的碼不受影響。
func guessWords() map[string]float64 {
	return map[string]float64{
		"你": 1e-3, "她": 9e-3, "好": 1e-3, "明": 1e-3, "朋": 1e-4, "日": 2e-2, "曰": 1e-5, "你好": 5e-3, "你明朋": 5e-3,
		"謝": 1e-4, "謝 好": .5, "你 曰": .9, "<s>": 1e-9, "妤": 1e-6, "<s> 妤": .5, "§": .05, "〇": 1e-5,
	}
}

// guessSession 的外殼會確認文字真的進了輸入框，kind 是靈米時用同樣的碼。
func guessSession(t *testing.T, kind string, style int) *sessionBox {
	t.Helper()
	return guessWordsSession(t, kind, style, guessWords())
}

func guessWordsSession(t *testing.T, kind string, style int, words map[string]float64) *sessionBox {
	t.Helper()
	data, user := quickPack(t, words), filepath.Join(t.TempDir(), "user.json")
	p, _ := inputstyle.Get("0c")
	e := connectEngine(t, startStyledIPC(t, data, 0, user, p, styleBits(p.Behavior, 0)|style))
	if kind != "cangjie" {
		spec := defaultTable()
		spec.longest, spec.rows = 5, []string{"a 日", "a 曰", "ab 明", "bb 朋", "vnd 好", "vpd 她", "vnn 妤", "onf 你", "yrhhi 謝", ", ，"}
		spec.write(t, user, kind)
	}
	s := &sessionBox{engine: e, id: e.openKind(kind).Session}
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	return s
}

// put 打出一個字，並確認它進了輸入框。
func (s *sessionBox) put(code, want string) {
	s.engine.Helper()
	s.typeKeys(code)
	if code != "," || s.composing() {
		s.key(" ")
	}
	if s.last.Commit != want {
		s.engine.Fatalf("%s 送出 %q，應為 %q", code, s.last.Commit, want)
	}
	s.confirm()
}

func (s *sessionBox) confirm() {
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: s.last.ContextID})
}

// guess 打一個沒有字的碼，回傳列出的猜測，再清掉。
func (s *sessionBox) guess(code string) []string {
	s.engine.Helper()
	s.typeKeys(code)
	got := itemTexts(s.key(" "))
	for s.composing() {
		s.press("Escape")
	}
	return got
}

func (s *sessionBox) wantGuess(code, want string) {
	s.engine.Helper()
	if got := s.guess(code); len(got) == 0 || got[0] != want {
		s.engine.Errorf("%s 的猜測 %q，第一個應為 %q", code, got, want)
	}
}

func TestGuessesFollowTheText(t *testing.T) {
	for _, kind := range []string{"cangjie", "table"} {
		t.Run(kind, func(t *testing.T) {
			s := guessSession(t, kind, 0)
			// vxd 可能是「好」vnd 或「她」vpd。
			s.wantGuess("vxd", "她")
			s.put("onf", "你")
			s.wantGuess("vxd", "好")
			// 清掉打錯的碼之後，前文還在。
			s.wantGuess("vxd", "好")
			// 打對的碼不看前文。
			if got := itemTexts(s.typeKeys("a")); !slices.Equal(got, []string{"日", "曰"}) {
				t.Errorf("a 的候選 %q", got)
			}
			s.press("Escape")
			// 前文是連續幾次送出的字：「你明」後面是「朋」。
			s.put("ab", "明")
			s.wantGuess("bbx", "朋")
			// 標點之後算新的一句。
			s.put("onf", "你")
			s.put(",", "，")
			s.wantGuess("vnx", "妤")
			s.wantGuess("vxd", "她")
			// 送出的字沒進輸入框，或游標移開了，就不看。
			s.put("onf", "你")
			s.send(proto.Request{Type: proto.Context, On: false})
			s.wantGuess("vxd", "她")
			s.typeKeys("onf")
			s.key(" ")
			s.wantGuess("vxd", "她")
			// 選了猜測的字，它也是前文。
			s.typeKeys("onff")
			s.key(" ")
			if i := slices.Index(itemTexts(s.last), "你"); i < 0 {
				t.Fatalf("onff 的猜測 %q", itemTexts(s.last))
			} else {
				s.send(proto.Request{Type: proto.Select, Index: i})
			}
			s.confirm()
			s.wantGuess("vxd", "好")
		})
	}
}

// 行列、大易按空白選字時直接打下一個字，會送出選到的字，同時開始組字。外殼只在沒有組字時核對輸入框，
// 但這時組字一定緊接在剛送出的字後面，那個字就是前文。
func TestGuessesFollowTheTextWithoutAPause(t *testing.T) {
	for _, c := range []struct{ kind, code, sent, next, common string }{
		{"dayi", "d.", "時", "暢", "勗"},
		{"array", "d,,i", "𡹖", "調", "嶸"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			words := map[string]float64{c.sent: 1e-3, c.next: 1e-3, c.common: 9e-3, c.sent + " " + c.next: .9}
			start := func(flags int) *sessionBox {
				t.Helper()
				s := builtinWordsSession(t, c.kind, "0c", flags, words)
				s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
				return s
			}
			// join 送出 sent，並開始打下一個字的第一碼；回傳外殼核對用的代號。
			join := func(s *sessionBox) uint64 {
				t.Helper()
				s.typeKeys(c.code)
				s.key(" ")
				if s.key("d"); s.last.Commit != c.sent || s.last.Text() == "" || s.last.ContextID == 0 {
					t.Fatalf("送出 %q、組字 %q、代號 %d", s.last.Commit, s.last.Text(), s.last.ContextID)
				}
				return s.last.ContextID
			}
			want := func(s *sessionBox, first, why string) {
				t.Helper()
				if got := itemTexts(s.key("*")); len(got) == 0 || got[0] != first {
					t.Errorf("%s：%q，第一個應為 %q", why, got, first)
				}
				s.press("Escape")
			}
			again := func(s *sessionBox, first, why string) {
				t.Helper()
				s.typeKeys("d")
				want(s, first, why)
			}

			s := start(0)
			again(s, c.common, "沒有前文")
			id := join(s)
			want(s, c.next, "組字緊接在剛送出的字後面")
			// 清掉組字之後游標可能已經移開，要外殼核對過才算。
			again(s, c.common, "清掉組字、還沒核對")
			s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
			again(s, c.next, "清掉組字、核對過")

			// Linux 的外殼在組字中也回報：還沒收到輸入框的更新時先說不符，收到後再確認。
			s = start(0)
			id = join(s)
			s.send(proto.Request{Type: proto.Context})
			want(s, c.next, "組字中回報不符")
			s = start(0)
			id = join(s)
			s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
			want(s, c.next, "組字中確認")
			again(s, c.next, "組字中確認過，清掉組字之後還在")
			s.send(proto.Request{Type: proto.Context})
			again(s, c.common, "之後輸入框的文字變了")

			s = start(0)
			id = join(s)
			s.send(proto.Request{Type: proto.Context, On: true, ContextID: id + 1})
			want(s, c.next, "組字中確認別的字")
			again(s, c.common, "組字中確認別的字，清掉組字之後")

			// 連續送出的字都是前文。
			s = start(0)
			join(s)
			s.press("Escape")
			join(s)
			want(s, c.next, "再送出一次")

			s = start(ipcDocumentContextOff)
			s.typeKeys(c.code + " d")
			want(s, c.common, "關掉「依前文選字」")
			s = builtinWordsSession(t, c.kind, "0c", 0, words)
			s.typeKeys(c.code + " d")
			want(s, c.common, "外殼沒有提供前文")
			s = start(0)
			for _, k := range append(strings.Split(c.code, ""), " ", "d", "*") {
				s.send(proto.Request{Type: proto.Key, Key: k, Private: true})
			}
			if got := itemTexts(s.last); len(got) == 0 || got[0] != c.common {
				t.Errorf("密碼欄：%q，第一個應為 %q", got, c.common)
			}
		})
	}
}

// 倉頡的碼有字時，猜測接在後面，順序也看前文。
func TestGuessesAfterRealCandidatesFollowTheText(t *testing.T) {
	s := guessSession(t, "cangjie", 0)
	order := func(want ...string) {
		t.Helper()
		if got := itemTexts(s.typeKeys("vnn")); len(got) < 3 || !slices.Equal(got[:3], want) {
			t.Errorf("vnn 的候選 %q，前三個應為 %q", got, want)
		}
		s.press("Escape")
	}
	s.put("vpd", "她")
	order("妤", "好", "齉")
	s.put("onf", "你")
	order("妤", "好", "齉")
	// 「她」vpd 不在 vnn 附近；ab 附近有「朋」bb 和「日」a。
	near := func(want string) {
		t.Helper()
		got := itemTexts(s.typeKeys("ab"))
		if len(got) < 2 || got[0] != "明" || got[1] != want {
			t.Errorf("ab 的候選 %q，應先列「明」再猜 %q", got, want)
		}
		s.press("Escape")
	}
	s.send(proto.Request{Type: proto.Context, On: false})
	near("日")
	s.put("onf", "你")
	s.put("ab", "明")
	near("朋")
}

// 沒有前文時看整個字的字頻，詞裡面的也算，碼表和倉頡一樣。單獨成詞時「她」比「好」常見。
func TestGuessesWithoutContextUseCharacterFrequency(t *testing.T) {
	words := map[string]float64{"她": 3e-3, "好": 1e-3, "你好": 5e-3}
	for _, kind := range []string{"cangjie", "table"} {
		s := guessWordsSession(t, kind, 0, words)
		s.wantGuess("vxd", "好")
		s.typeKeys("v*d")
		if got := itemTexts(s.last); len(got) < 2 || got[0] != "好" || got[1] != "她" {
			t.Errorf("%s：v*d 的候選 %q", kind, got)
		}
		s.press("Escape")
	}
}

func TestGuessesWithoutContext(t *testing.T) {
	// 關掉「依前文選字」。
	s := guessSession(t, "cangjie", ipcDocumentContextOff)
	s.put("onf", "你")
	s.wantGuess("vxd", "她")
	// 輸出簡體字時，前文仍是送出前的繁體。
	s = guessSession(t, "cangjie", 0)
	s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	s.put("yrhhi", "谢")
	s.wantGuess("vxd", "好")
	// 私密的輸入框不留前文。
	for _, k := range []string{"o", "n", "f", " "} {
		s.send(proto.Request{Type: proto.Key, Key: k, Private: true})
	}
	if s.last.Commit != "你" {
		t.Fatalf("送出 %q", s.last.Commit)
	}
	s.confirm()
	s.wantGuess("vxd", "她")
	// 中間打了英文也算斷開。
	s.put("onf", "你")
	s.send(proto.Request{Type: proto.Toggle})
	s.key("a")
	s.confirm()
	s.send(proto.Request{Type: proto.Toggle})
	s.wantGuess("vxd", "她")
}
