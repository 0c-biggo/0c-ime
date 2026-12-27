//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestQuickTabCompletion(t *testing.T) {
	words := quickWords()
	words["世界"] = .08
	s := quickSessionWith(t, "0c", 0, words)
	if snap := s.typeKeys("pt"); snap.Text() != "世" || snap.Suggestion != "界" || snap.Candidates == nil || !snap.Candidates.AutoListed {
		t.Fatalf("速成應同時保留候選和提示：%+v", snap)
	}
	if snap := s.key("Tab"); snap.Text() != "世界" || snap.Commit != "" || snap.Candidates != nil || snap.Suggestion != "" {
		t.Fatalf("Tab 後仍可編輯：%+v", snap)
	}
	s.key("Backspace")
	s.wantText("世")
	s.key("Tab")
	s.wantCommit("Enter", "世界")
	s.typeKeys("ptw")
	if s.last.Suggestion != "" {
		t.Fatal("未打完的碼不提示")
	}
	s.key("l")
	s.wantCommit("Enter", "世界")
	s.typeKeys("pt")
	if snap := s.key("Down"); snap.Suggestion != "" || snap.Candidates == nil {
		t.Fatalf("手動選字保留原本的 Tab 操作：%+v", snap)
	}
}

func TestZigenTabCompletion(t *testing.T) {
	for _, kind := range []string{"cangjie", "lingmi", "table"} {
		t.Run(kind, func(t *testing.T) {
			s := guessSession(t, kind, 0)
			if snap := s.typeKeys("onf"); snap.Suggestion != "你好" || snap.Commit != "" || snap.Candidates == nil || snap.Candidates.Items[0].Text != "你" {
				t.Fatalf("候選與要送出的補全：%+v", snap)
			}
			s.wantCommit("Tab", "你好")
			if snap := s.key("Tab"); snap.Handled || snap.Commit != "" {
				t.Fatalf("空閒 Tab 要交給應用程式：%+v", snap)
			}
			s.typeKeys("onf")
			s.wantCommit(" ", "你")
			s.confirm()
			if snap := s.typeKeys("ab"); snap.Suggestion != "明朋" {
				t.Fatalf("提示不重複已送出的你：%+v", snap)
			}
			s.wantCommit("Tab", "明朋")
			s.typeKeys("onf")
			if snap := s.send(proto.Request{Type: proto.Key, Key: "Tab", Private: true}); snap.Commit != "" || snap.Suggestion != "" {
				t.Fatalf("私密輸入不接受先前提示：%+v", snap)
			}
		})
	}
}

func TestZigenBuiltinTabCompletion(t *testing.T) {
	for _, tc := range []struct{ kind, code, word string }{{"array", "caf", "汗水"}, {"dayi", "cc", "比較"}} {
		words := quickWords()
		words[tc.word] = .1
		s := builtinWordsSession(t, tc.kind, "0c", 0, words)
		s.typeKeys(tc.code)
		s.key(" ")
		if snap := s.last; snap.Suggestion != tc.word || snap.Candidates == nil {
			t.Fatalf("%s 選字時應有提示：%+v", tc.kind, snap)
		}
		s.wantCommit("Tab", tc.word)
		s.typeKeys(tc.code)
		s.press(" ", "Down")
		if s.last.Suggestion != "" {
			t.Fatalf("移動反白後仍有上一個字的提示：%+v", s.last)
		}
	}
}

func TestZigenCompletionOff(t *testing.T) {
	root, words := hostDir(t), quickWords()
	words["世界"], words["你好"] = .1, .1
	hostSettings(t, root, []byte(`{"selection":"statistical","chinese_completion":false}`))
	h := runHost(t, nativeHost(t), root, quickPack(t, words))
	for kind, keys := range map[string][]string{"cangjie": {"o", "n", "f"}, "quick": {"p", "t"}} {
		r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: kind})
		if !r.OK {
			t.Fatal(r)
		}
		before := h.keys(r.Session, keys...)
		after := h.keys(r.Session, "Tab")
		if before.Suggestion != "" || after.Suggestion != "" || after.Commit != "" || after.Text() != before.Text() {
			t.Fatalf("%s 關閉提示後不能補字：%+v → %+v", kind, before, after)
		}
		h.keys(r.Session, "Enter")
	}
	h.op("drain")
	h.wait()
}

func TestQuickCompletionPreservesTabStyle(t *testing.T) {
	for _, preset := range []string{"chewing", "mcbopomofo"} {
		words := quickWords()
		words["世界"] = .08
		s := quickSessionWith(t, preset, 0, words)
		if snap := s.typeKeys("pt"); snap.Suggestion != "界" || snap.SuggestionKey != "Right" {
			t.Fatalf("%s 提示：%+v", preset, snap)
		}
		s.key("Tab")
		if s.last.Text() == "世界" {
			t.Fatalf("%s 的 Tab 不該接受補全", preset)
		}
		s.send(proto.Request{Type: proto.Cancel})
		s.typeKeys("pt")
		s.key("Right")
		s.wantText("世界")
		s.wantCommit("Enter", "世界")
	}
}

func TestZigenCompletionRequiresExactCode(t *testing.T) {
	s := guessSession(t, "cangjie", 0)
	for _, keys := range []string{"o", "o*f", "onff "} {
		snap := s.typeKeys(keys)
		if snap.Suggestion != "" {
			t.Fatalf("%q 不該有提示：%+v", keys, snap)
		}
		if next := s.key("Tab"); next.Text() != snap.Text() || next.Commit != "" {
			t.Fatalf("%q 的 Tab 不該補字：%+v", keys, next)
		}
		s.send(proto.Request{Type: proto.Cancel})
	}
	s.typeKeys("onf")
	if snap := s.send(proto.Request{Type: proto.Complete, Word: "你們"}); snap.Handled || snap.Commit != "" || snap.Suggestion != "你好" {
		t.Fatalf("不能接受別的補全：%+v", snap)
	}
	if snap := s.send(proto.Request{Type: proto.Accept}); !snap.Handled || snap.Commit != "你好" {
		t.Fatal(snap)
	}
	s.typeKeys("onf")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "你" {
		t.Fatalf("失焦不能自動補字：%+v", snap)
	}
}

func TestZigenCompletionUsesOnlyConfirmedText(t *testing.T) {
	for _, style := range []int{0, ipcDocumentContextOff} {
		s := guessSession(t, "cangjie", style)
		s.typeKeys("onf")
		s.wantCommit(" ", "你")
		if style != 0 {
			s.confirm()
		}
		if snap := s.typeKeys("ab"); snap.Suggestion != "" {
			t.Fatalf("不能用停用或未確認的前文：%+v", snap)
		}
		s.wantCommit(" ", "明")
	}
}

// 逐字輸入只在候選的尾端補字。碼表本身的詞、送出時才做的簡體轉換都要保留。
func TestZigenCompletionOutput(t *testing.T) {
	words := guessWords()
	words["謝謝"] = .02
	s := guessWordsSession(t, "cangjie", 0, words)
	s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	if snap := s.typeKeys("yrhhi"); snap.Suggestion != "謝謝" {
		t.Fatal(snap)
	}
	s.wantCommit("Tab", "谢谢")
	s.typeKeys("yrhhi")
	s.wantCommit(" ", "谢")

	words = quickWords()
	words["世界觀"] = .09
	data, user := quickPack(t, words), filepath.Join(t.TempDir(), "user.json")
	defaultTable().write(t, user, "table")
	p, _ := inputstyle.Get("0c")
	e := connectEngine(t, startStyledIPC(t, data, 0, user, p, styleBits(p.Behavior, 0)))
	s = &sessionBox{engine: e, id: e.openKind("table").Session}
	if snap := s.typeKeys("xyz"); snap.Suggestion != "世界觀" {
		t.Fatal(snap)
	}
	s.wantCommit("Tab", "世界觀")
	s.typeKeys("xyz")
	s.wantCommit(" ", "世界")
}
