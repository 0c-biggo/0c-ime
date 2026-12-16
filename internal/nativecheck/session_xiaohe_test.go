//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"reflect"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func liveXiaohe(t *testing.T, toneless bool) *touchProbe {
	t.Helper()
	setup := "s\t4\t0"
	if toneless {
		setup = "s\t4\t4"
	}
	return openProbe(t, sessiontest.Pinyin, setup)
}

// 不打聲調時音節收成後緊接著的 1–5 是這個音節的聲調：ni3hc 是「你好」、你標三聲；nihc3 的 3 標在「好」。
// 結果跟打聲調時打同樣的鍵相同。
func TestXiaoheToneDigitAfterLiveConversion(t *testing.T) {
	syls := func(s *touchProbe) string {
		return strings.Join(s.Syls, " ")
	}
	ni, hao := string(zhuyin.Untone("ㄋㄧ")), string(zhuyin.Untone("ㄏㄠ"))
	for _, c := range []struct{ keys, text, syls string }{
		{"ni3hc", "你好", "ㄋㄧˇ " + hao},
		{"nihc3", "你好", ni + " ㄏㄠˇ"},
		{"ni3hc3", "你好", "ㄋㄧˇ ㄏㄠˇ"},
		{"ni3de5", "你的", "ㄋㄧˇ ㄉㄜ˙"},
		{"ni33", "你3", "ㄋㄧˇ"},         // 一個音節只標一次，之後的數字照字面（同漢語拼音的 ni33）
		{"ni3hc32", "你好2", "ㄋㄧˇ ㄏㄠˇ"}, //
	} {
		s := liveXiaohe(t, true)
		snap := s.typeKeys(c.keys)
		if snap.Text() != c.text {
			t.Errorf("不打聲調 %q 組字 %q，應為 %q", c.keys, snap.Text(), c.text)
		}
		if got := syls(s); !strings.HasPrefix(got, c.syls) {
			t.Errorf("不打聲調 %q 的音節 %q，應為 %q", c.keys, got, c.syls)
		}
		if snap := s.key(" "); snap.Commit != c.text {
			t.Errorf("不打聲調 %q␣ 送出 %q，應為 %q", c.keys, snap.Commit, c.text)
		}
	}
	// 跟打聲調時的 ni3 完全相同。
	toned, live := liveXiaohe(t, false), liveXiaohe(t, true)
	a, b := toned.typeKeys("ni3"), live.typeKeys("ni3")
	a.Revision, b.Revision = 0, 0
	if !reflect.DeepEqual(a, b) {
		t.Errorf("ni3：打聲調 %+v\n不打聲調 %+v", a, b)
	}
}

// 聲調數字只標剛收成、還沒接下一鍵的音節；其他情況同漢語拼音排列。
func TestXiaoheToneDigitEdges(t *testing.T) {
	// 已經按了下一個聲母鍵：數字是落單聲母的聲調，收不成音節，同漢語拼音的 nih3：不收、響鈴，按鍵留著。
	s := liveXiaohe(t, true)

	s.typeKeys("nih")
	if snap := s.key("3"); !snap.Handled || !snap.Bell || snap.Text() != "你h" {
		t.Errorf("nih3 應響鈴並留著 h：bell=%v 組字 %q", snap.Bell, snap.Text())
	}
	if snap := s.key("c"); snap.Text() != "你好" || !zhuyin.Syllable(s.Syls[1]).Untoned() {
		t.Errorf("nih3c 組字 %q、音節 %v", snap.Text(), s.Syls)
	}
	// 這個聲調沒有字（hei2）：同漢語拼音，不收、響鈴，字照舊不打聲調；接著打對的聲調照收。
	s = liveXiaohe(t, true)

	s.typeKeys("hw")
	if snap := s.key("2"); !snap.Bell || snap.Text() != "黑" || !zhuyin.Syllable(s.Syls[0]).Untoned() {
		t.Errorf("hw2 應響鈴、留著不打聲調的黑：bell=%v 組字 %q 音節 %v", snap.Bell, snap.Text(), s.Syls)
	}
	if snap := s.key("1"); snap.Bell || snap.Text() != "黑" || s.Syls[0] != "ㄏㄟ" {
		t.Errorf("hw21 組字 %q、音節 %v", snap.Text(), s.Syls)
	}
	// 候選開著時數字照舊是選字。
	s = liveXiaohe(t, true)
	s.typeKeys("ni")
	if snap := s.key(proto.KeyDown); snap.Candidates == nil {
		t.Fatal("↓ 沒有開候選")
	}
	if snap := s.key("1"); snap.Candidates != nil || snap.Text() != "你" || !zhuyin.Syllable(s.Syls[0]).Untoned() {
		t.Errorf("候選開著時 1 應選字：組字 %q、音節 %v", snap.Text(), s.Syls)
	}
	// 中間有別的按鍵（移動游標）之後，數字照一般規則。
	s = liveXiaohe(t, true)
	s.typeKeys("ni")
	s.key(proto.KeyLeft)
	s.key(proto.KeyRight)
	if snap := s.key("3"); snap.Text() != "你3" || !zhuyin.Syllable(s.Syls[0]).Untoned() {
		t.Errorf("移動游標後 3 應照字面：組字 %q、音節 %v", snap.Text(), s.Syls)
	}
	// 打聲調時不變：數字收進還沒收的兩鍵（ni3hc 的 hc 還在等聲調）。
	s = liveXiaohe(t, false)
	if snap := s.typeKeys("ni3hc"); snap.Text() != "你hao" {
		t.Errorf("打聲調 ni3hc 組字 %q", snap.Text())
	}
}

// j q x y 後面的 ü 打 v 也可以（jv＝ju，同 Rime 小鶴雙拼），打聲調與不打聲調都一樣。
func TestXiaoheJVIsJU(t *testing.T) {
	want := map[string]zhuyin.Syllable{"jv": "ㄐㄩ", "qv": "ㄑㄩ", "xv": "ㄒㄩ", "yv": "ㄩ", "ju": "ㄐㄩ", "lv": "ㄌㄩ"}
	for _, toneless := range []bool{false, true} {
		for pair, base := range want {
			s := liveXiaohe(t, toneless)

			snap := s.typeKeys(pair + "4")
			if snap.Bell || len(s.Syls) != 1 || s.Syls[0] != string(base.WithTone(4)) {
				t.Errorf("toneless=%v %s4：bell=%v 音節 %v", toneless, pair, snap.Bell, s.Syls)
			}
		}
	}
}
