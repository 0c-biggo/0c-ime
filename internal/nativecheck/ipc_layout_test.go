//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func etenSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.ETen, ipcEtenLayout)
}

func hsuSession(t *testing.T) *sessionBox {
	t.Helper()
	return openBox(t, sessiontest.Hsu, ipcHsuLayout)
}

func TestETenTypesSyllables(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"xo3", "我"},          // ㄨ x、ㄛ o、ˇ 3
		{"ce03", "想"},         // ㄒ c、ㄧ e、ㄤ 0
		{". ", "吃"},           // ㄔ .、一聲空白
		{"/4", "是"},           // ㄕ /、ˋ 4
		{"'3", "此"},           // ' 是 ㄘ，不是頓號
		{"'4", "次"},           //
		{"=4", "二"},           // = 是 ㄦ，不開 Emoji 選單
		{", ", "知"},           // , 是 ㄓ
		{"7u4", "去"},          // 7 是 ㄑ、u 是 ㄩ
		{";4", "字"},           // ; 是 ㄗ
		{"dr1", "的"},          // 1 是輕聲
		{"f- ge-3", "風景"},     // - 是 ㄥ
		{"b8 ", "班"},          // 8 是 ㄢ
		{"9 ", "嗯"},           // 9 是 ㄣ
		{"02", "昂"},           // 0 是 ㄤ、2 是 ˊ
		{"ma1", "嘛"},          //
		{"xo3ce03. ", "我想吃"},  //
		{"xo3/4'3=4", "我是此二"}, //
	} {
		s := etenSession(t)
		if snap := s.typeKeys(c.keys); !snap.Handled || snap.Text() != c.want {
			t.Errorf("倚天 %q 應組出 %q，實際 %q（%+v）", c.keys, c.want, snap.Text(), snap)
		}
	}
}

func TestETenToneAndIdleKeys(t *testing.T) {
	s := etenSession(t)
	// 沒有組字時，不是注音鍵的 5、6 與空白交還應用程式；7 8 9 0 = ' 是注音鍵，開始組字。
	for _, k := range []string{"5", "6", " "} {
		if s.key(k).Handled {
			t.Errorf("倚天閒置時 %q 應交還應用程式", k)
		}
	}
	// 聲調鍵 1–4 先以數字留在組字區，緊接空白是聲調符號（#135，見 tone_mark_test.go）。
	for _, k := range []string{"1", "2", "3", "4"} {
		s := etenSession(t)
		if snap := s.key(k); !snap.Handled || snap.Text() != k || snap.Candidates != nil {
			t.Errorf("倚天閒置時聲調鍵 %q 留在組字區：%+v", k, snap)
		}
	}
	for _, k := range []string{"7", "8", "9", "0", "=", "'", ";", ",", ".", "/", "-"} {
		s := etenSession(t)
		if snap := s.key(k); !snap.Handled || !s.composing() || snap.Candidates != nil {
			t.Errorf("倚天閒置時 %q 是注音鍵，應開始組字：%+v", k, snap)
		}
	}
	// 組字中 5、6 照字面留在組字區（同標準排列的落單聲調鍵）。
	s = etenSession(t)
	s.typeKeys(layout.ETen.Keys("ㄨㄛˇ"))
	if snap := s.key("5"); !snap.Handled || snap.Text() != "我5" {
		t.Fatalf("組字中 5 照字面保留：%+v", snap)
	}
}

func TestETenPunctuation(t *testing.T) {
	s := etenSession(t)
	if snap := s.key("\\"); !snap.Handled || snap.Text() != "、" {
		t.Fatalf("倚天的頓號用 \\：%+v", snap)
	}
	s.key(proto.KeyEscape)
	s.typeKeys(layout.ETen.Keys("ㄨㄛˇ"))
	for k, want := range map[string]string{"<": "，", ">": "。", "?": "？", ":": "：", "\"": "；", "[": "「", "]": "」"} {
		s := etenSession(t)
		s.typeKeys(layout.ETen.Keys("ㄨㄛˇ"))
		if snap := s.key(k); snap.Text() != "我"+want {
			t.Errorf("倚天 Shift 標點 %q 應為 %q：%q", k, want, snap.Text())
		}
	}
	// 組字中 ' 仍是 ㄘ：我＋此。
	s = etenSession(t)
	s.typeKeys(layout.ETen.Keys("ㄨㄛˇ"))
	if snap := s.typeKeys("'3"); snap.Text() != "我此" {
		t.Fatalf("組字中的 ' 是 ㄘ：%q", snap.Text())
	}
}

func TestETenDisablesEmojiEquals(t *testing.T) {
	s := etenSession(t)

	if snap := s.key("="); snap.Candidates != nil || !snap.Handled || snap.Text() != "ㄦ" {
		t.Fatalf("倚天的 = 是 ㄦ，不開 Emoji 選單：%+v", snap)
	}
	if snap := s.key("2"); snap.Text() != "而" && snap.Text() != "兒" {
		t.Fatalf("=2 組出 ㄦˊ：%q", snap.Text())
	}
	// 組字中也一樣。
	if snap := s.typeKeys("=4"); snap.Candidates != nil || len([]rune(snap.Text())) != 2 {
		t.Fatalf("組字中的 = 也是 ㄦ：%+v", snap)
	}
}

func TestHsuTypesSentences(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"gen tem ", "今天"},     // g 接 ㄧ 改成 ㄐ（新酷音的容錯）
		{"jen tem ", "今天"},     // j 接 ㄧ 是 ㄐ
		{"jen tem vej", "今天氣"}, // v 接 ㄧ 是 ㄑ；j 在注音之後是 ˋ
		{"hnfhwf", "很好"},       // n 有聲母時是 ㄣ、f 是 ˇ
		{"xhfmns", "我們"},       // h 有介音時是 ㄛ、s 是輕聲
		{"vuj", "去"},           //
		{"gxl umd", "公園"},      // l 是 ㄥ、m 是 ㄢ、d 是 ˊ
		{"smjbxj", "散步"},       //
		{"cj", "是"},            // c 單獨是 ㄕ
		{"j ", "知"},            // j 單獨是 ㄓ
		{"cekf", "想"},          // c 接 ㄧ 是 ㄒ
		{"cke", "ㄒㄧㄤ"},         // 按鍵順序不同也是 ㄒㄧㄤ，還沒按聲調
		{"m ", "安"},            // 只打 ㄇ 就按聲調：ㄢ
		{"hd", "哦"},            // ㄏ → ㄛ
		{"lj", "二"},            // ㄌ → ㄦ
		{"dgs", "的"},           // d 在空的暫存是 ㄉ，g 有聲母時是 ㄜ
		{"jgj", "這"},           //
		{"aj", "次"},            // a 單打是 ㄘ
		{"e ", "一"},            // e 單打是 ㄧ
		{"gen tem tem veaj", "今天天ㄑㄧㄟˋ"}, // 沒有字的音節原樣留下（#109）
	} {
		s := hsuSession(t)
		if snap := s.typeKeys(c.keys); !snap.Handled || snap.Text() != c.want {
			t.Errorf("許氏 %q 應組出 %q，實際 %q（%+v）", c.keys, c.want, snap.Text(), snap)
		}
	}
}

// 「今天天氣很好我們去公園散步」的許氏按鍵一路打完，Enter 送出。
func TestHsuCommitsSentence(t *testing.T) {
	s := hsuSession(t)
	s.typeKeys("gen tem tem vejhnfhwfxhfmnsvujgxl umdsmjbxj")
	if snap := s.key(proto.KeyEnter); snap.Commit != "今天天氣很好我們去公園散步" {
		t.Errorf("送出 %q", snap.Commit)
	}
}

func TestHsuBackspace(t *testing.T) {
	s := hsuSession(t)
	s.typeKeys("cke")
	if snap := s.key(proto.KeyBackspace); snap.Text() != "ㄕㄤ" {
		t.Errorf("退一格應為 ㄕㄤ：%q", snap.Text())
	}
	if snap := s.typeKeys("ef"); snap.Text() != "想" {
		t.Errorf("再打 ef 應為「想」：%q", snap.Text())
	}
	s.typeKeys("je")
	if snap := s.key(proto.KeyBackspace); snap.Text() != "想ㄓ" {
		t.Errorf("je 退一格是 j 的 ㄓ：%q", snap.Text())
	}
}

// #85：沒有字、原樣留下的音節，緊接著的介音／韻母鍵依那個音節按聲調前的注音解讀：
// 許氏打 ㄍㄨㄜˊ（gxgd）沒有字，接著的 h 是要把 ㄜ 改成 ㄛ（國），不是新音節的 ㄏ。
func TestHsuRetypeSyllableLiteral(t *testing.T) {
	s := hsuSession(t)
	snap := s.typeKeys("gxgd")
	if snap.Text() != "ㄍㄨㄜˊ" {
		t.Fatalf("ㄍㄨㄜˊ 沒有字應原樣留下：%q", snap.Text())
	}
	if snap = s.typeKeys("hd"); snap.Text() != "國" {
		t.Errorf("接著的 h 是 ㄛ：%q", snap.Text())
	}
}

func TestHsuBackspaceAfterRetype(t *testing.T) {
	s := hsuSession(t)
	s.typeKeys("gxgdh")
	if snap := s.key(proto.KeyBackspace); unfinished(snap) != "ㄍㄨㄜ" {
		t.Fatalf("許氏改韻母後按退格應還原前一鍵的讀音，得到 %+v", snap)
	}
}

// #158：倚天 41 鍵中英混打。判斷以注音字符為準：聲調在 1 2 3 4、= 是 ㄦ、. , 是聲母。
func TestETenMixedInput(t *testing.T) {
	for _, c := range []struct{ keys, want string }{
		{"ne3hz3", "你好"},
		{"/4", "是"},
		{"dr1", "的"},
		{"=4", "二"},
		{"hello ", "hello "},
		{"hellone3", "hello你"},
		{"hello/4", "hello是"},
		{"hello ne3hz3", "hello 你好"},
		{"win10 ", "win10 "},
		{"mp3", "mp3"},
		{"2026 ", "2026 "},
		{". ", ". "},
		{"kevin87", "kevin87"},
	} {
		s := mixedDataBox(t, englishBoundaryData(t), ipcMixedInput|ipcEtenLayout, false, "")
		s.typeKeys(c.keys)
		if got := s.key(proto.KeyEnter).Commit; got != c.want {
			t.Errorf("倚天混打 %q：%q，要 %q", c.keys, got, c.want)
		}
	}
}
