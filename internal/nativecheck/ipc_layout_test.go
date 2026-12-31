//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/emoji"
	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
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

// #467：只有用反引號開啟的倚天符號表能用等號進入 Emoji，等號本身仍是 ㄦ。
func TestETenEmojiFromSymbolMenu(t *testing.T) {
	s := etenSession(t)
	if snap := s.press("=", proto.KeyTab); snap.Text() != "ㄦ" || snap.Candidates != nil {
		t.Fatalf("= Tab 保留原注音：%+v", snap)
	}
	s.key(proto.KeyEscape)
	open := s.press("`", "=")
	if !open.Handled || open.Text() != "" || open.Commit != "" || !reflect.DeepEqual(open.Candidates, newSession(t).key("=").Candidates) {
		t.Fatalf("倚天符號表轉入的選單應與標準排列按等號相同：%+v", open.Candidates)
	}
	if got := s.send(proto.Request{Type: proto.Select, Index: emoji.ID("😂")}); got.Commit != "😂" || !got.PersonalChanged {
		t.Fatalf("沒有組字時選取後直接送出：%+v", got)
	}
	if c := s.press("`", "=").Candidates; c == nil || len(c.Items) < 2 || c.Items[0].ID != emoji.EqualsID || c.Items[1].Text != "😂" {
		t.Fatalf("保留等號首項與最近使用的表情：%+v", c)
	}
	if snap := s.key("="); snap.Commit != "=" || snap.PersonalChanged || snap.Candidates != nil {
		t.Fatalf("再按等號只送出一個等號：%+v", snap)
	}
}

// 正式詞庫直接檢查 C 引擎的讀音提示、候選與提交文字。
func TestMixedLayoutPack(t *testing.T) {
	data := os.Getenv("ZC_NATIVE_DATA")
	if data == "" {
		t.Skip("未指定完整資料包")
	}
	eten := mixedDataBox(t, data, ipcMixedInput|ipcEtenLayout, false, "")
	checkETenMixedEquals(t, eten)
	for _, tc := range []struct{ key, reading string }{{".", "ㄔ"}, {",", "ㄓ"}} {
		snap := eten.typeKeys("ne3" + tc.key)
		if snap.ReadingHint == nil || snap.ReadingHint.Text != tc.reading {
			t.Errorf("倚天 %q 讀音提示 %v，要 %s", tc.key, snap.ReadingHint, tc.reading)
		}
		// 倚天兩鍵都是聲母，原按鍵不應排在第二項。
		c := eten.press(" ", proto.KeyDown).Candidates
		if c == nil || len(c.Items) < 2 || c.Items[1].Text == tc.key+" " {
			t.Errorf("倚天 %q 候選順序錯誤：%+v", tc.key, c)
		}
		eten.press(proto.KeyEscape, proto.KeyEnter)
	}
}

// 內建英文詞典沒有 id，等號可能先開啟 Emoji。固定前綴詞表，只測排列對錯鍵切分的影響。
func TestMixedLayoutTypoPrefix(t *testing.T) {
	lex, sys, words := sessiontest.EnglishBoundary()
	for _, word := range []string{"id", "version", "speed"} {
		words = append(words, english.Word{Text: word, Weight: 65})
	}
	// 讓 b4 和 g 加空白都有可選的字，才測得出型號被誤切成中文。
	for _, tc := range []struct{ word, reading string }{{"日", "ㄖˋ"}, {"師", "ㄕ"}} {
		lex.Add(lexicon.Entry{Surface: tc.word, Reading: zhuyin.ParseReading(tc.reading), PRW: 1})
		sys.SetUni(tc.word, 5e-4)
	}
	data := mixedData(t, lex, sys, words)
	eten := mixedDataBox(t, data, ipcMixedInput|ipcEtenLayout, false, "")
	standard := mixedDataBox(t, data, ipcMixedInput, false, "")
	for _, tc := range []struct {
		s          *sessionBox
		keys, want string
	}{
		{eten, "id=foo3ne3", "id=foo3你"},
		{eten, "hello'foo3ne3", "hello'foo3你"},
		{standard, "version=v3b4", "version=v3b4"},
		{standard, "speed=4g ", "speed=4g "},
		{standard, "id=foo3su3", "id=foo3su3"},
		{standard, "hello'foo3su3", "hello'foo3su3"},
		{standard, "qji3su3", "qji3你"},
	} {
		tc.s.typeKeys(tc.keys)
		if got := tc.s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 送出 %q，要 %q", tc.keys, got, tc.want)
		}
	}
}

func TestETenMixedEquals(t *testing.T) {
	checkETenMixedEquals(t, openBox(t, sessiontest.ETen, ipcEtenLayout|ipcMixedInput))
}

func checkETenMixedEquals(t *testing.T, s *sessionBox) {
	t.Helper()
	if got := s.key("="); got.Text() != "ㄦ" || got.Candidates != nil {
		t.Errorf("倚天單按等號應顯示 ㄦ：%+v", got)
	}
	if got := s.key(proto.KeyEnter).Commit; got != "ㄦ" {
		t.Errorf("倚天等號應送出 ㄦ，得到 %q", got)
	}
	if got := s.press("=", proto.KeyTab, proto.KeyEnter).Commit; got != "ㄦ" {
		t.Errorf("Tab 後應送出 ㄦ，得到 %q", got)
	}
	if got := s.press("=", proto.KeyDown, proto.KeyEscape, "4", proto.KeyEnter).Commit; got != "二" {
		t.Errorf("取消選單後應可接聲調組出二，得到 %q", got)
	}
	if got := s.press("=", proto.KeyDown, "1", proto.KeyEnter).Commit; got != "=" {
		t.Errorf("手選原按鍵應送出 =，得到 %q", got)
	}
	s.typeKeys("xo3=")
	s.press(proto.KeyDown, "1")
	s.typeKeys("xo3")
	if got := s.key(proto.KeyEnter).Commit; got != "我=我" {
		t.Errorf("選回等號後應能繼續打注音，得到 %q", got)
	}
	if got := s.press("2", "=", proto.KeyDown, "2", "4", proto.KeyEnter).Commit; got != "2二" {
		t.Errorf("數字後手選 ㄦ 仍可接聲調，得到 %q", got)
	}
	for _, keys := range []string{"= ", "hello=world", "hello = world", "1=", "2=(1+1)", "2=4", "3=", "4="} {
		s.typeKeys(keys)
		if got := s.key(proto.KeyEnter).Commit; got != keys {
			t.Errorf("倚天 %q 應保留等號，得到 %q", keys, got)
		}
	}
}

// 即使用混打，倚天也只從符號表進入 Emoji，直接打 =4 仍是「二」。
func TestETenMixedEmojiFromSymbolMenu(t *testing.T) {
	s := openBox(t, sessiontest.ETen, ipcEtenLayout|ipcMixedInput)
	if got := s.typeKeys("=4"); got.Text() != "二" || got.Candidates != nil {
		t.Fatalf("=4 應組出二：%+v", got)
	}
	if got := s.press("`", "="); got.Candidates == nil || got.Candidates.Kind != "emoji" {
		t.Fatalf("符號表按 = 應開啟 Emoji：%+v", got)
	}
	if got := s.key(proto.KeyEscape); got.Text() != "二" || got.Candidates != nil {
		t.Fatalf("取消應保留原本的組字：%+v", got)
	}
}

func TestETenEmojiKeepsComposition(t *testing.T) {
	s := etenSession(t)
	s.typeKeys("xo3ce03") // 我想
	before := s.key(proto.KeyLeft)
	if snap := s.press("`", proto.KeyTab, "=", proto.KeyEscape); snap.Text() != "我想" || snap.Cursor != before.Cursor || snap.Candidates != nil {
		t.Fatalf("取消後保留組字與游標：%+v", snap)
	}
	s.press("`", "=")
	if snap := pickSymbol(t, s, "😂"); snap.Text() != "我😂想" || snap.Commit != "" {
		t.Fatalf("在游標處插入表情：%+v", snap)
	}
	s.key("x")
	if snap := s.press("`", "=", proto.KeyEscape); snap.Text() != "我😂ㄨ想" {
		t.Fatalf("取消後保留未完成的注音：%+v", snap)
	}
	if snap := s.press("`", "=", "="); snap.Text() != "我😂ㄨ=想" || snap.Commit != "" {
		t.Fatalf("未完成注音後插入等號：%+v", snap)
	}
}

func TestETenEmojiTabs(t *testing.T) {
	s := openBox(t, sessiontest.ETen, ipcEtenLayout|ipcHideEquals)
	addSpacingPhrases(t, s, "我的片語")
	if c := s.press("`", proto.KeyTab, "=").Candidates; c == nil || c.Kind != "emoji" || len(c.Items) == 0 || c.Items[0].Text == "=" {
		t.Fatalf("符號表換過頁也能轉入 Emoji，沿用隱藏等號：%+v", c)
	}
	if c := s.key(proto.KeyTab).Candidates; c == nil || c.Kind != "kaomoji" {
		t.Fatalf("Tab 切到顏文字：%+v", c)
	}
	if snap := s.press(proto.KeyTab, "1"); snap.Commit != "我的片語" {
		t.Fatalf("選取我的片語：%+v", snap)
	}
	if c := s.press("`", "=").Candidates; c == nil || c.Kind != "phrases" {
		t.Fatalf("記得上次選用的分頁：%+v", c)
	}
}

func TestETenEmojiLeavesOtherSymbolMenusAlone(t *testing.T) {
	// 微軟參考的反引號是全形標點前導，沒有開符號表。
	p := basicStyle()
	p.Rules.Punctuation = "microsoft"
	if snap := openStyledBox(t, sessiontest.ETen, ipcEtenLayout, p).press("`", "="); snap.Text() != "＝" || snap.Candidates != nil {
		t.Fatalf("全形標點前導仍打全形等號：%+v", snap)
	}
	for _, tc := range []struct {
		name          string
		flags         int
		private, edit bool
	}{
		{"關閉 Emoji", ipcEtenLayout | ipcNoEmoji, false, false},
		{"私密欄位", ipcEtenLayout, true, false},
		{"按 ↑ 修改符號", ipcEtenLayout, false, true},
		{"標準排列", 0, false, false},
		{"許氏排列", ipcHsuLayout, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openBox(t, sessiontest.ETen, tc.flags)
			key := func(k string) proto.Snapshot {
				return s.send(proto.Request{Type: proto.Key, Key: k, Private: tc.private})
			}
			if tc.edit {
				s.typeKeys("xo3<")
				key(proto.KeyUp)
				key(proto.KeyTab)
			} else {
				key("`")
			}
			before := s.last
			if symbolTab(s) == "" || tc.edit && before.Candidates.Length == 0 {
				t.Fatalf("符號表未開啟：%+v", before)
			}
			if snap := key("="); !snap.Handled || !reflect.DeepEqual(snap.Candidates, before.Candidates) || snap.Text() != before.Text() || snap.Commit != "" {
				t.Fatalf("等號應留在原來的符號表：%+v", snap)
			}
		})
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
