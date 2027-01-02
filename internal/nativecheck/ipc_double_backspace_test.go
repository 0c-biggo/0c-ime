//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/product"
)

const ipcDoubleBackspace = 1 << 21 // 間隔 200 毫秒

func (s *sessionBox) erase(want string, handled bool) {
	s.engine.Helper()
	if snap := s.key(proto.KeyBackspace); snap.Text() != want || snap.Handled != handled || snap.Commit != "" {
		s.engine.Fatalf("Backspace 後組字 %q、handled=%v、送出 %q，應為 %q、%v", snap.Text(), snap.Handled, snap.Commit, want, handled)
	}
}

// 五碼連按五下：第一下刪一碼，第二下清光，後面三下沒有作用，第六下才交給程式刪文件裡的字。
func TestDoubleBackspaceClearsCode(t *testing.T) {
	s := cangjieSession(t, "0c", ipcDoubleBackspace)
	s.typeKeys("qqqqq")
	s.erase("手手手手", true)
	// Linux 的外殼在按鍵之間更新前文與顯示欄數，不算中斷連按。
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	s.send(proto.Request{Type: proto.Display})
	for range 4 {
		s.erase("", true)
	}
	s.erase("", false)

	// 按過空白、列著猜測的錯碼一樣能清。
	s.typeKeys("vq ")
	s.erase("女", true)
	s.erase("", true)
	s.erase("", false)

	// 含 * 的碼，清完重打正常。
	s.typeKeys("v*d")
	s.erase("女*", true)
	s.erase("", true)
	s.typeKeys("vnd")
	s.wantCommit(" ", "好")
	s.erase("", false)
}

func TestDoubleBackspaceOff(t *testing.T) {
	s := cangjieSession(t, "0c", 0)
	s.typeKeys("vnd")
	s.erase("女弓", true)
	s.erase("女", true)
	s.erase("", true)
	s.erase("", false)
}

// 中間打過字根就重新算，慢慢按照舊一次刪一碼，清除後停一下再按，Backspace 就交給程式。
func TestDoubleBackspaceNeedsTwoQuickPresses(t *testing.T) {
	s := cangjieSession(t, "0c", ipcDoubleBackspace)
	s.typeKeys("vnd")
	s.erase("女弓", true)
	s.typeKeys("d")
	s.erase("女弓", true)
	s.send(proto.Request{Type: proto.Cancel})

	s.typeKeys("qqqqq")
	s.erase("手手手手", true)
	s.engine.advance(s.engine.conn)
	s.erase("手手手", true)
	s.erase("", true)
	s.engine.advance(s.engine.conn)
	s.erase("", false)
}

// 行列按空白後列著選字，也走同一條規則。速成照舊一次刪一個。
func TestDoubleBackspaceOtherKinds(t *testing.T) {
	s := builtinSession(t, "array", "0c", ipcDoubleBackspace)
	s.typeKeys("caf")
	s.key(" ")
	s.wantMenu("3v1-4-", "汗汙汧", "123", 0)
	s.erase("3v1-", true)
	s.erase("", true)
	s.erase("", true)
	s.erase("", false)

	// 打完碼先刪一鍵、再按空白就不算連按，選字時的 Backspace 照舊一次刪一碼。
	s.typeKeys("caff")
	s.key(proto.KeyBackspace)
	s.key(" ")
	s.erase("3v1-", true)
	s.erase("", true)

	q := quickSessionWith(t, "0c", ipcDoubleBackspace, quickWords())
	q.typeKeys("hihi")
	before := len([]rune(q.last.Text()))
	q.key(proto.KeyBackspace)
	q.key(proto.KeyBackspace)
	if got := len([]rune(q.last.Text())); before != 2 || got != 0 {
		t.Fatalf("速成 %d 個字，刪兩次剩 %d", before, got)
	}
}

// 經過正式引擎的設定檔。兩下隔的時間在設定內算連按，超過就不算；不在選單裡的值當成關閉。
func TestZigenDoubleBackspaceSetting(t *testing.T) {
	for _, tc := range []struct {
		settings, health string
		gap              time.Duration
		clears           bool
	}{
		{`{"double_backspace_ms":100}`, "100", 0, true},
		{`{"double_backspace_ms":100}`, "100", 120 * time.Millisecond, false},
		{`{"double_backspace_ms":130}`, "130", 0, true},
		{`{"double_backspace_ms":130}`, "130", 150 * time.Millisecond, false},
		{`{"double_backspace_ms":150}`, "150", 0, true},
		{`{"double_backspace_ms":170}`, "170", 0, true},
		{`{"double_backspace_ms":170}`, "170", 190 * time.Millisecond, false},
		{`{"double_backspace_ms":200}`, "200", 100 * time.Millisecond, true},
		{`{"double_backspace_ms":200}`, "200", 220 * time.Millisecond, false},
		{`{}`, "0", 0, false},
		{`{"double_backspace_ms":250}`, "0", 0, false},
		{`{"double_backspace_ms":300}`, "0", 0, false},
	} {
		root := hostDir(t)
		hostSettings(t, root, []byte(tc.settings))
		h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
		if got, ok := h.op("health").Info["double_backspace_ms"]; (ok || product.Zigen) && got != tc.health {
			t.Errorf("%s 回報 %q", tc.settings, got)
		}
		r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
		h.keys(r.Session, "v", "n", "d", "Backspace")
		time.Sleep(tc.gap)
		snap := h.keys(r.Session, "Backspace")
		if (snap.Text() == "") != tc.clears {
			t.Errorf("%s 連按兩次後組字 %q", tc.settings, snap.Text())
		}
		h.keys(r.Session, "Escape")
		h.op("drain")
		h.wait()
	}
}

// 間隔設到最短時，清掉後 0.3 秒內多按的仍不刪文件裡的字。
func TestZigenDoubleBackspaceKeepsGuard(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"double_backspace_ms":100}`))
	h := runHost(t, nativeHost(t), root, quickPack(t, quickWords()))
	r := exchange(t, h.c, ipc.Envelope{Op: ipc.OpOpen, Kind: "cangjie"})
	if snap := h.keys(r.Session, "v", "n", "d", "f", "Backspace", "Backspace"); snap.Text() != "" {
		t.Fatalf("沒有清掉：%q", snap.Text())
	}
	time.Sleep(180 * time.Millisecond)
	if snap := h.keys(r.Session, "Backspace"); !snap.Handled {
		t.Error("0.18 秒後多按的 Backspace 交給了程式")
	}
	time.Sleep(400 * time.Millisecond)
	if snap := h.keys(r.Session, "Backspace"); snap.Handled {
		t.Error("停過 0.3 秒後還在收 Backspace")
	}
	h.op("drain")
	h.wait()
}
