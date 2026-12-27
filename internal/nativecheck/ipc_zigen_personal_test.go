//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 跟靈犀字根安裝版一樣，這份使用者目錄專門給字根用。
const rootWords = 1 << 24

func zigenPhrase(t *testing.T, e *engineIPC, q proto.VocabRequest) *proto.VocabResponse {
	t.Helper()
	r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpVocab, Vocab: &q})
	if !r.OK || r.Vocab == nil || !r.Vocab.OK {
		t.Fatalf("%+v %+v", r, r.Vocab)
	}
	return r.Vocab
}

func TestZigenCustomCompletion(t *testing.T) {
	s := guessSession(t, "cangjie", rootWords)
	e := s.engine
	added := zigenPhrase(t, e, proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"你明實業股份有限公司", "你明工作室"}})
	if snap := s.typeKeys("onf"); snap.Suggestion != "你明實業股份有限公司" {
		t.Fatal(snap)
	}
	s.wantCommit(" ", "你")
	s.confirm()
	if snap := s.typeKeys("ab"); snap.Suggestion != "明實業股份有限公司" {
		t.Fatal(snap)
	}
	s.wantCommit("Tab", "明實業股份有限公司")
	q := &sessionBox{engine: e, id: e.openKind("quick").Session}
	if snap := q.typeKeys("ofab"); snap.Suggestion != "實業股份有限公司" {
		t.Fatal(snap)
	}
	q.key("Tab")
	q.wantText("你明實業股份有限公司")
	q.key("Backspace")
	q.wantCommit("Enter", "你明實業股份有限公")
	s.typeKeys("onf")
	zigenPhrase(t, e, proto.VocabRequest{Op: proto.VocabPhraseRemove, IDs: []uint64{added.Phrases[0].ID}})
	if snap := s.key("Tab"); snap.Commit != "" || snap.Suggestion != "你明工作室" {
		t.Fatal(snap)
	}
	s.wantCommit("Tab", "你明工作室")
	q.typeKeys("of")
	if snap := q.send(proto.Request{Type: proto.Key, Key: "Tab", Private: true}); snap.Suggestion != "" || snap.Text() != "你" {
		t.Fatal(snap)
	}
}

func TestZigenSharedLearning(t *testing.T) {
	words := guessWords()
	words["你明"] = 1e-6
	words["你好"] = .9
	data, user := quickPack(t, words), filepath.Join(t.TempDir(), "user.json")
	open := func(t *testing.T, flags int) *engineIPC {
		p, _ := inputstyle.Get("0c")
		return connectEngine(t, startStyledIPC(t, data, flags, user, p, styleBits(p.Behavior, flags)|rootWords))
	}
	box := func(e *engineIPC, kind string) *sessionBox {
		s := &sessionBox{engine: e, id: e.openKind(kind).Session}
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		return s
	}
	t.Run("逐字輸入", func(t *testing.T) {
		e := open(t, 0)
		s := box(e, "cangjie")
		for i := 0; i < 2; i++ {
			if snap := s.typeKeys("onf"); snap.Suggestion != "你好" {
				t.Fatal(snap)
			}
			s.wantCommit(" ", "你")
			s.confirm()
			s.put("ab", "明")
		}
		q := box(e, "quick")
		if snap := q.typeKeys("of"); snap.Suggestion != "明" {
			t.Fatal(snap)
		}
		q.key("Tab")
		q.wantCommit("Enter", "你明")
	})
	t.Run("重啟和清除", func(t *testing.T) {
		e := open(t, 0)
		s := box(e, "cangjie")
		if snap := s.typeKeys("onf"); snap.Suggestion != "你明" {
			t.Fatal(snap)
		}
		zigenPhrase(t, e, proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"明日公司"}})
		if r := e.call(e.conn, ipc.OpResetPersonal); !r.OK {
			t.Fatal(r)
		}
		if snap := s.key("Tab"); snap.Commit != "" {
			t.Fatal(snap)
		}
		s.send(proto.Request{Type: proto.Cancel})
		if snap := s.typeKeys("onf"); snap.Suggestion != "你好" {
			t.Fatal(snap)
		}
		s.send(proto.Request{Type: proto.Cancel})
		if snap := s.typeKeys("ab"); snap.Suggestion != "明日公司" {
			t.Fatal(snap)
		}
	})
	t.Run("速成完整提交", func(t *testing.T) {
		e := open(t, 0)
		q := box(e, "quick")
		for i := 0; i < 3; i++ {
			q.typeKeys("ofab")
			q.wantCommit("Enter", "你明")
		}
		if snap := box(e, "cangjie").typeKeys("onf"); snap.Suggestion != "你明" {
			t.Fatal(snap)
		}
	})
}

func TestZigenDoesNotLearn(t *testing.T) {
	for _, mode := range []string{"off", "private", "paused", "unconfirmed", "blur", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			user := filepath.Join(t.TempDir(), "user.json")
			t.Cleanup(func() {
				if _, err := os.Stat(user); !os.IsNotExist(err) {
					t.Errorf("不該寫入紀錄：%v", err)
				}
			})
			flags := 0
			if mode == "off" {
				flags = ipcNoLearning
			}
			p, _ := inputstyle.Get("0c")
			e := connectEngine(t, startStyledIPC(t, quickPack(t, guessWords()), flags, user, p, styleBits(p.Behavior, flags)|rootWords))
			if mode == "unconfirmed" {
				s := &sessionBox{engine: e, id: e.openKind("cangjie").Session}
				s.typeKeys("onf")
				s.wantCommit(" ", "你")
				s.typeKeys("vnd")
				s.wantCommit(" ", "好")
				return
			}
			q := &sessionBox{engine: e, id: e.openKind("quick").Session}
			if mode == "paused" {
				q.send(proto.Request{Type: proto.Pause, On: true})
			}
			zigenPhrase(t, e, proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"你明"}})
			q.typeKeys("of")
			if mode == "off" && q.last.Suggestion != "明" {
				t.Fatal(q.last)
			}
			q.typeKeys("ab")
			switch mode {
			case "cancel":
				q.send(proto.Request{Type: proto.Cancel})
			case "blur":
				q.send(proto.Request{Type: proto.Commit})
			default:
				q.send(proto.Request{Type: proto.Key, Key: "Enter", Private: mode == "private"})
			}
		})
	}
}

func TestZigenCustomOrderAndLength(t *testing.T) {
	s := guessSession(t, "cangjie", rootWords)
	e := s.engine
	long := "你" + strings.Repeat("明", 30) + "𠀀"
	added := zigenPhrase(t, e, proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"你好", long, "你明"}})
	if snap := s.typeKeys("onf"); snap.Suggestion != "你好" {
		t.Fatal(snap)
	}
	s.send(proto.Request{Type: proto.Cancel})
	zigenPhrase(t, e, proto.VocabRequest{Op: proto.VocabPhraseMove, ID: added.Phrases[1].ID, To: 0})
	if snap := s.typeKeys("onf"); snap.Suggestion != long {
		t.Fatal(snap)
	}
	s.wantCommit("Tab", long)
	q := &sessionBox{engine: e, id: e.openKind("quick").Session}
	if snap := q.typeKeys("of"); snap.Suggestion != strings.TrimPrefix(long, "你") {
		t.Fatal(snap)
	}
	q.key("Tab")
	q.wantText(long)
	q.send(proto.Request{Type: proto.Cancel})
	// 更常用的同前綴自訂詞會升到前面。重設後回到手動排序。
	for i := 0; i < 3; i++ {
		s.put("onf", "你")
		s.put("ab", "明")
	}
	if snap := q.typeKeys("of"); snap.Suggestion != "明" {
		t.Fatal(snap)
	}
	q.send(proto.Request{Type: proto.Cancel})
	if r := e.call(e.conn, ipc.OpResetPersonal); !r.OK {
		t.Fatal(r)
	}
	if snap := q.typeKeys("of"); snap.Suggestion != strings.TrimPrefix(long, "你") {
		t.Fatal(snap)
	}
}
