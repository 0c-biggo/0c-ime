//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 英文模式的自動補字候選只能用 Tab 接受，數字是文字：不標鍵。
func TestSelectionKeysEnglishAutocompleteUnlabeled(t *testing.T) {
	s := autocompleteSession(t, ipcAltKeys)
	snap := s.typeKeys("hel")
	if snap.Candidates == nil {
		t.Fatal("要有補字候選")
	}
	if got := itemKeys(snap); got != "" {
		t.Fatalf("英文補字不標鍵：%q", got)
	}
}

// 倉頡、速成打碼時字母是字根：選字鍵設成字母，自動列出的字照樣標數字，也用數字選；速成按 ↓ 之後才標字母。
func TestSelectionKeysWhileTypingRoots(t *testing.T) {
	open := func(kind string) *sessionBox {
		p, _ := inputstyle.Get("0c")
		p.Behavior.SelectionKeys = "asdfghjkl;"
		user := filepath.Join(t.TempDir(), "user.json")
		e := connectEngine(t, startStyledIPC(t, quickPack(t, quickWords()), 0, user, p, styleBits(p.Behavior, 0)))
		return &sessionBox{engine: e, id: e.openKind(kind).Session}
	}
	listed := func(kind string, snap proto.Snapshot, keys string) {
		t.Helper()
		if snap.Candidates == nil {
			t.Fatalf("%s沒有候選", kind)
		}
		if got := itemKeys(snap); got == "" || !strings.HasPrefix(keys, got) {
			t.Fatalf("%s標 %q", kind, got)
		}
	}
	c := open("cangjie")
	snap := c.typeKeys("onf")
	listed("倉頡打碼時", snap, "1234567890")
	c.wantCommit("1", snap.Candidates.Items[0].Text)

	q := open("quick")
	listed("速成自動列出時", q.typeKeys("of"), "1234567890")
	listed("速成按 ↓ 之後", q.key("Down"), "asdfghjkl;")
}
