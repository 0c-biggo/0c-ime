//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// 「日曰」同碼。「好」vnd 打錯一碼可能是「她」vpd、「妤」vnn。ab 是「明」，也是「朋」bb 打錯一碼。
var cangjieCodes = map[rune][]string{
	'日': {"a"}, '曰': {"a"}, '明': {"ab"}, '朋': {"bb"}, '好': {"vnd"}, '她': {"vpd"}, '妤': {"vnn"}, '你': {"onf"}, '他': {"opd"},
	'謝': {"yrhhi"}, '。': {"zxab"}, '§': {"yrk"}, '〇': {"yrx"}, '齉': {"vnh"},
}

func cangjieLexicon(t *testing.T, probs map[string]float64) *lexicon.Compact {
	t.Helper()
	words := []lexicon.Entry{{Surface: "妤"}, {Surface: "朋友"}, {Surface: "謝"}, {Surface: "齉", Rare: true}}
	for w := range probs {
		if !strings.Contains(w, " ") {
			words = append(words, lexicon.Entry{Surface: w})
		}
	}
	extra := map[string]float64{"妤": 1e-6, "朋友": 4e-4, "謝": 1e-4, "齉": 1e-9}
	lex, err := lexicon.Build(zigen.Chars(words, cangjieCodes, nil, func(w string) float64 {
		if p, ok := extra[w]; ok {
			return p
		}
		return probs[w]
	}))
	if err != nil {
		t.Fatal(err)
	}
	return lex
}

func cangjieSession(t *testing.T, preset string, flags int) *sessionBox {
	t.Helper()
	data := quickPack(t, quickWords())
	p, ok := inputstyle.Get(preset)
	if !ok {
		t.Fatalf("沒有操作習慣 %s", preset)
	}
	e := connectEngine(t, startStyledIPC(t, data, flags, filepath.Join(t.TempDir(), "user.json"), p, styleBits(p.Behavior, flags)))
	return &sessionBox{engine: e, id: e.openKind("cangjie").Session}
}

// 按完後應送出 want，不留組字。
func (s *sessionBox) wantCommit(key, want string) {
	s.engine.Helper()
	if snap := s.key(key); !snap.Handled || snap.Commit != want || snap.Text() != "" || snap.Candidates != nil {
		s.engine.Fatalf("按 %q 送出 %q、組字 %q、候選 %+v，應送出 %q", key, snap.Commit, snap.Text(), snap.Candidates, want)
	}
}

func TestCangjieSpaceSendsFirst(t *testing.T) {
	for _, preset := range quickPresets {
		for _, flags := range []int{0, ipcHsuLayout, ipcXiaoheLayout | ipcToneOptional, ipcMixedInput | ipcNineSegment | ipcAutocomplete, ipcSharedMode} {
			t.Run(fmt.Sprint(preset, flags), func(t *testing.T) {
				s := cangjieSession(t, preset, flags)
				if snap := s.typeKeys("vnd"); snap.Text() != "女弓木" || snap.Commit != "" {
					t.Fatalf("組字 %q", snap.Text())
				}
				s.wantCommit(" ", "好")
				s.typeKeys("yrhhi")
				s.wantCommit(" ", "謝")
				// 同碼字照字頻排，數字與數字鍵盤都能選。
				if got := itemTexts(s.typeKeys("a")); !slices.Equal(got, []string{"日", "曰"}) {
					t.Fatalf("a 的候選 %q", got)
				}
				s.wantCommit("2", "曰")
				s.typeKeys("a")
				s.wantCommit("KP2", "曰")
				s.typeKeys("a")
				s.wantCommit(" ", "日")
				s.typeKeys("a")
				s.send(proto.Request{Type: proto.Select, Index: 1})
				if s.last.Commit != "曰" || s.composing() {
					t.Fatalf("滑鼠選字送出 %q", s.last.Commit)
				}
				s.typeKeys("a")
				s.press("Down")
				// ↓ 依操作習慣移動反白或翻頁，空白送出反白的字。
				c := s.last.Candidates
				s.wantCommit(" ", c.Items[c.Highlight].Text)
				s.typeKeys("zxab")
				s.wantCommit(proto.KeyEnter, "。")
			})
		}
	}
}

func TestCangjieGuessesWrongCode(t *testing.T) {
	s := cangjieSession(t, "0c", 0)
	// 碼有字：猜測排在正確的字後面，標出正確的碼。
	snap := s.typeKeys("vnd")
	if got := itemTexts(snap); !slices.Equal(got, []string{"好", "她", "妤", "齉"}) {
		t.Fatalf("候選 %q", got)
	}
	if items := snap.Candidates.Items; items[0].Note != "" || items[1].Note != "猜測 女心木" {
		t.Errorf("標示 %q、%q", items[0].Note, items[1].Note)
	}
	s.wantCommit("2", "她")
	// 沒有字的碼照樣收下，空白列出猜測，不送出。
	for _, c := range []struct{ name, code, want string }{
		{"打錯", "vxd", "她"}, {"少打", "nd", "好"}, {"多打", "vndd", "好"}, {"對調", "vdn", "好"}, {"五碼對調", "yrhih", "謝"},
	} {
		if snap := s.typeKeys(c.code); snap.Candidates != nil || snap.Commit != "" || snap.Bell {
			t.Errorf("%s：打完 %s 就有候選 %q、送出 %q", c.name, c.code, itemTexts(snap), snap.Commit)
		}
		if snap := s.key(" "); snap.Commit != "" || !slices.Contains(itemTexts(snap), c.want) {
			t.Errorf("%s：%s 的猜測 %q、送出 %q", c.name, c.code, itemTexts(snap), snap.Commit)
		}
		first := itemTexts(s.last)[0]
		s.wantCommit(" ", first)
	}
	// 什麼都猜不到就響鈴，碼還在，可以刪掉重打。
	s.typeKeys("qqqqq")
	if snap := s.key(" "); !snap.Bell || snap.Candidates != nil || snap.Text() != "手手手手手" {
		t.Errorf("猜不到時 %+v", snap)
	}
	if snap := s.key("q"); !snap.Bell || snap.Text() != "手手手手手" {
		t.Errorf("第六碼 %+v", snap)
	}
	s.press("Escape")
	if s.composing() {
		t.Error("Esc 沒有清掉碼")
	}
}

func TestCangjieEditingAndPunctuation(t *testing.T) {
	s := cangjieSession(t, "0c", 0)
	s.typeKeys("vnd")
	if snap := s.key(proto.KeyBackspace); snap.Text() != "女弓" {
		t.Errorf("退格後 %q", snap.Text())
	}
	s.typeKeys("d")
	// 標點跟在後面時先送前一個字，單獨打也直接送。
	s.wantCommit(",", "好，")
	s.wantCommit(",", "，")
	// 沒有字的碼不能被標點或數字悄悄送成字母。
	s.typeKeys("vq")
	for _, k := range []string{",", "1", "KP1", "Tab", "Delete", "Left"} {
		if snap := s.key(k); snap.Commit != "" || snap.Text() != "女手" || !snap.Handled {
			t.Errorf("按 %q 後組字 %q、送出 %q", k, snap.Text(), snap.Commit)
		}
	}
	s.wantCommit(proto.KeyEnter, "vq")
	// 沒在打字時，數字、空白和編輯鍵交給應用程式。
	for _, k := range []string{"1", proto.KeyEnter, proto.KeyBackspace, "Left"} {
		if snap := s.key(k); snap.Handled || snap.Commit != "" {
			t.Errorf("閒置時按 %q：%+v", k, snap)
		}
	}
	// 切到英文或離開輸入框時，打完的字送出，不留在組字區。
	s.typeKeys("vnd")
	if snap := s.send(proto.Request{Type: proto.Toggle}); snap.Commit != "好" || s.composing() {
		t.Errorf("切換英文時送出 %q", snap.Commit)
	}
	s.send(proto.Request{Type: proto.Toggle})
	s.typeKeys("vnd")
	if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != "好" || s.composing() {
		t.Errorf("離開輸入框時送出 %q", snap.Commit)
	}
}

// 微軟的操作習慣先按 ` 再按符號鍵打全形標點，倉頡也要等下一個鍵。
func TestCangjieMicrosoftPrefix(t *testing.T) {
	s := cangjieSession(t, "microsoft", 0)
	prefix := func(want string) {
		t.Helper()
		if snap := s.key("`"); snap.Text() != want || snap.Commit != "" || !snap.Handled {
			t.Fatalf("按 ` 後組字 %q、送出 %q，應為組字 %q", snap.Text(), snap.Commit, want)
		}
	}
	prefix("`")
	s.wantCommit(",", "，")
	s.typeKeys("vnd")
	prefix("好`")
	s.wantCommit(",", "好，")
	prefix("`")
	s.wantCommit(proto.KeyEnter, "`")
	prefix("`")
	if snap := s.key(proto.KeyEscape); !snap.Handled || snap.Commit != "" || s.composing() {
		t.Fatalf("Esc 後組字 %q、送出 %q", snap.Text(), snap.Commit)
	}
	// 沒有跟著符號時照常打字。
	prefix("`")
	if snap := s.key(proto.KeyBackspace); snap.Commit != "" || s.composing() {
		t.Fatalf("退格後組字 %q、送出 %q", snap.Text(), snap.Commit)
	}
	s.typeKeys("vnd")
	s.wantCommit(" ", "好")
	// ` 後面的字母不是字根，照字面打成全形，不留下 `。
	prefix("`")
	s.wantCommit("v", "ｖ")
	s.typeKeys("vnd")
	s.wantCommit(" ", "好")
}

// 候選一直都列著，要求重新列出時不動。
func TestCangjieCandidatesRequest(t *testing.T) {
	s := cangjieSession(t, "0c", 0)
	s.send(proto.Request{Type: proto.Candidates})
	s.typeKeys("a")
	if snap := s.send(proto.Request{Type: proto.Candidates}); snap.Commit != "" || !slices.Equal(itemTexts(snap), []string{"日", "曰"}) {
		t.Fatalf("候選 %q、送出 %q", itemTexts(snap), snap.Commit)
	}
	s.wantCommit("2", "曰")
}

func TestCangjieSimplifiedOutput(t *testing.T) {
	s := cangjieSession(t, "0c", 0)
	s.send(proto.Request{Type: proto.OutputSimplified, On: true})
	s.typeKeys("yrhhi")
	s.wantCommit(" ", "谢")
}

// 三種輸入框同時存在，彼此不影響。速成沒有資料時倉頡照常。
func TestCangjieWithOtherKinds(t *testing.T) {
	data := quickPack(t, quickWords())
	e := connectEngine(t, startIPC(t, data, 0))
	boxes := map[string]*sessionBox{}
	for _, kind := range []string{"zhuyin", "quick", "cangjie"} {
		boxes[kind] = &sessionBox{engine: e, id: e.openKind(kind).Session}
	}
	boxes["zhuyin"].typeKeys("su3")
	boxes["quick"].typeKeys("of")
	boxes["cangjie"].typeKeys("vnd")
	boxes["zhuyin"].typeKeys("cl3")
	boxes["quick"].typeKeys("vd")
	boxes["cangjie"].wantCommit(" ", "好")
	boxes["zhuyin"].wantText("你好")
	boxes["quick"].wantText("你好")

	editRoots(t, data, func(files map[string]any) { delete(files, "quick.bin") })
	e = connectEngine(t, startIPC(t, data, 0))
	if r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpOpen, Kind: "quick"}); r.OK {
		t.Errorf("沒有速成資料卻開啟了：%+v", r)
	}
	s := &sessionBox{engine: e, id: e.openKind("cangjie").Session}
	s.typeKeys("onf")
	s.wantCommit(" ", "你")
}

func TestCangjieSurvivesRandomKeys(t *testing.T) {
	keys := append(strings.Fields("1 2 9 KP1 KP+ Left Right Home End Down Up PageDown PageUp Backspace Delete Escape Enter Tab BackTab ShiftLeft ShiftRight ShiftDelete ShiftBackspace ShiftSpace , A ` = ?"), " ", " ", " ")
	for i, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := cangjieSession(t, preset, ipcAutocomplete)
			r := rand.New(rand.NewPCG(2, uint64(i)))
			for range 3000 {
				switch x := r.IntN(100); {
				case x < 55:
					s.key(string("vndpabqzxyrhi"[r.IntN(13)]))
				case x < 95:
					s.key(keys[r.IntN(len(keys))])
				case x < 96:
					s.send(proto.Request{Type: proto.Candidates})
				case x < 97:
					s.send(proto.Request{Type: proto.Select, Index: r.IntN(3)})
				case x < 98:
					s.send(proto.Request{Type: proto.Cursor, To: r.IntN(3)})
				case x < 99:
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
