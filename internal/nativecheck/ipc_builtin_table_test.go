//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/tables"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

const ipcDayiAddress = 1 << 30

// 行列、大易用出貨的碼表（data/zigen）。
func builtinSession(t *testing.T, kind, preset string, flags int) *sessionBox {
	t.Helper()
	return builtinWordsSession(t, kind, preset, flags, quickWords())
}

func builtinPack(t *testing.T, kind string, words map[string]float64) string {
	t.Helper()
	data := quickPack(t, words)
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("../../data/zigen", name))
		if name == "dayi4.tsv" && os.IsNotExist(err) {
			t.Skip("這份原始碼不含大易")
		}
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var table *tables.Builtin
	var err error
	if kind == "array" {
		table, err = zigen.Array(read("array30.tsv"))
	} else {
		table, err = zigen.Dayi(read("dayi4.tsv"), read("dayi-symbols.tsv"))
	}
	if err != nil {
		t.Fatal(err)
	}
	b, err := table.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "zigen", kind+".bin"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func builtinWordsSession(t *testing.T, kind, preset string, flags int, words map[string]float64) *sessionBox {
	t.Helper()
	data := builtinPack(t, kind, words)
	p, ok := inputstyle.Get(preset)
	if !ok {
		t.Fatalf("沒有操作習慣 %s", preset)
	}
	bits := styleBits(p.Behavior, flags) | flags&ipcDocumentContextOff
	e := connectEngine(t, startStyledIPC(t, data, flags&^ipcDocumentContextOff, filepath.Join(t.TempDir(), "user.json"), p, bits))
	return &sessionBox{engine: e, id: e.openKind(kind).Session}
}

// wantMenu 檢查組字、這一頁的字與選字鍵標籤（按不到的寫成 .），以及反白（沒有反白是 -1）。
func (s *sessionBox) wantMenu(text, words, keys string, highlight int) {
	s.engine.Helper()
	snap, labels := s.last, ""
	if snap.Candidates == nil {
		s.engine.Fatalf("沒有候選：組字 %q、送出 %q", snap.Text(), snap.Commit)
	}
	for _, it := range snap.Candidates.Items {
		labels += map[bool]string{true: ".", false: it.Key}[it.Key == ""]
	}
	if got := strings.Join(itemTexts(snap), ""); snap.Text() != text || got != words || labels != keys || snap.Candidates.Highlight != highlight {
		s.engine.Fatalf("組字 %q、候選 %q、標籤 %q、反白 %d；應為 %q %q %q %d", snap.Text(), got, labels, snap.Candidates.Highlight, text, words, keys, highlight)
	}
}

func TestArrayQuickCodes(t *testing.T) {
	for _, preset := range quickPresets {
		s := builtinSession(t, "array", preset, 0)
		// 沒在打字時數字鍵還是數字。
		if snap := s.key("1"); snap.Handled || snap.Commit != "" {
			t.Fatalf("%s：沒在打字的數字 %+v", preset, snap)
		}
		s.typeKeys("a")
		s.wantMenu("1-", "一到聽現政弄兩而面要", "1234567890", -1)
		s.wantCommit("2", "到")
		s.typeKeys("a")
		s.wantCommit("KP0", "要")
		s.typeKeys("a")
		s.wantCommit(" ", "一")
		// 有空格時數字照原本的格號。
		s.typeKeys(".,")
		s.wantMenu("9v8v", "狄逖", "16", -1)
		if snap := s.key("2"); !snap.Handled || snap.Commit != "" || snap.Text() != "9v8v" || !snap.Bell {
			t.Fatalf("%s：空格 %+v", preset, snap)
		}
		s.wantCommit("6", "逖")
		// 標點前先收下完整的碼，不是簡碼。
		s.typeKeys(".,")
		first := s.key(" ").Commit
		s.typeKeys(".,")
		s.wantCommit("!", first+"！")
		s.typeKeys(".,")
		if snap := s.send(proto.Request{Type: proto.Commit}); snap.Commit != first {
			t.Errorf("失焦送出 %q，應為 %q", snap.Commit, first)
		}
	}
}

func TestArraySelection(t *testing.T) {
	s := builtinSession(t, "array", "0c", 0)
	// 還沒按空白就能用數字選。
	s.typeKeys("caf")
	s.wantMenu("3v1-4-", "汗汙汧", "123", -1)
	s.wantCommit("2", "汙")
	// 按空白留著選，再按送第一個。
	s.typeKeys("caf")
	if snap := s.key(" "); snap.Commit != "" {
		t.Fatalf("同碼的字直接送出 %q", snap.Commit)
	}
	s.wantMenu("3v1-4-", "汗汙汧", "123", 0)
	s.wantCommit(" ", "汗")
	s.typeKeys("caf")
	s.press(" ", "Down")
	s.wantCommit(proto.KeyEnter, "汙")
	// 直接打下一個字，先送第一個。
	s.typeKeys("caf")
	s.key(" ")
	if snap := s.key("a"); snap.Commit != "汗" || snap.Text() != "1-" {
		t.Fatalf("接著打：送出 %q、組字 %q", snap.Commit, snap.Text())
	}
	s.press("Escape")
	s.typeKeys("caf")
	s.key(" ")
	s.wantCommit("!", "汗！")
	s.typeKeys("caf")
	s.key(" ")
	if snap := s.key("9"); snap.Commit != "" || !snap.Bell || snap.Text() != "3v1-4-" {
		t.Errorf("沒有第九個字 %+v", snap)
	}
	s.key(proto.KeyBackspace)
	if snap := s.last; snap.Text() != "3v1-" || snap.Commit != "" {
		t.Errorf("退格後 %q", snap.Text())
	}
	s.typeKeys("f")
	s.key(" ")
	if snap := s.key(proto.KeyEscape); snap.Text() != "" || snap.Commit != "" || snap.Candidates != nil {
		t.Errorf("Esc 後 %+v", snap)
	}
	// 只有一個字，空白就送。
	s.typeKeys("aa")
	s.wantCommit(" ", "二")
	// 超過一頁時空白翻頁，翻完回到第一頁。
	s.typeKeys("....i")
	s.key(" ")
	s.wantMenu("9v9v9v9v8^", "彡犭夂攵乑夊爫㐅㸚𠂆", "1234567890", 0)
	s.key(" ")
	s.wantMenu("9v9v9v9v8^", "𢼫𧰨𫜵𰀪", "1234", 0)
	s.key(" ")
	s.wantMenu("9v9v9v9v8^", "彡犭夂攵乑夊爫㐅㸚𠂆", "1234567890", 0)
	s.press(" ")
	s.wantCommit("2", "𧰨")
}

func TestArraySymbols(t *testing.T) {
	s := builtinSession(t, "array", "0c", 0)
	// w 後面的數字是符號表，不是選字。
	s.typeKeys("w")
	s.wantMenu("2^", "女", ".", 0)
	s.key("1")
	s.wantMenu("2^1", "，、。．‧；：？！︰", "1234567890", 0)
	s.key(" ")
	s.wantMenu("2^1", "…‥﹐﹑﹒·﹔﹕﹖﹗", "1234567890", 0)
	s.wantCommit("1", "…")
	s.typeKeys("w1")
	s.wantCommit("3", "。")
	s.typeKeys("w1")
	if snap := s.key("a"); snap.Commit != "，" || snap.Text() != "1-" {
		t.Errorf("符號後接著打：送出 %q、組字 %q", snap.Commit, snap.Text())
	}
	s.press("Escape")
	s.typeKeys("w")
	s.wantCommit(" ", "女")
}

// 碼表裡有符號，猜字時不列。hg 後面接數字、,m 都是符號的碼。
func TestBuiltinTableGuessesHanOnly(t *testing.T) {
	for kind, codes := range map[string][]string{"array": {"cafz", "hgz"}, "dayi": {"ccz", ",mz"}} {
		s := builtinSession(t, kind, "0c", 0)
		for _, code := range codes {
			s.typeKeys(code)
			if s.last.Candidates != nil {
				t.Fatalf("%s %s 有字，換一個碼測", kind, code)
			}
			if s.key(" "); s.last.Candidates == nil {
				t.Fatalf("%s %s 沒有猜測", kind, code)
			}
			for _, w := range itemTexts(s.last) {
				if []rune(w)[0] < 0x3400 {
					t.Errorf("%s %s 猜測列出 %q", kind, code, w)
				}
			}
			// 接著打的是新的碼。
			if snap := s.key("a"); snap.Commit != "" || len([]rune(snap.Text())) > 2 {
				t.Errorf("%s %s 之後接著打：送出 %q、組字 %q", kind, code, snap.Commit, snap.Text())
			}
			s.press("Escape")
		}
	}
}

func TestDayiSelection(t *testing.T) {
	for _, preset := range quickPresets {
		s := builtinSession(t, "dayi", preset, 0)
		// 打完碼按空白才開始選，之前不標選字鍵。
		s.typeKeys("cc")
		s.wantMenu("鹿鹿", "比麀庀廘", "....", -1)
		s.key(" ")
		s.wantMenu("鹿鹿", "比麀庀廘", "␣'[]", 0)
		s.wantCommit("'", "麀")
		s.typeKeys("cc ")
		s.wantCommit(" ", "比")
		s.typeKeys("cc ")
		if snap := s.key("a"); snap.Commit != "比" || snap.Text() != "人" {
			t.Fatalf("%s 接著打：送出 %q、組字 %q", preset, snap.Commit, snap.Text())
		}
		s.press("Escape")
		// 數字鍵是字根，不選字。
		s.typeKeys("cc ")
		if snap := s.key("6"); snap.Commit != "比" || snap.Text() != "車" {
			t.Fatalf("%s 接著打 6：送出 %q、組字 %q", preset, snap.Commit, snap.Text())
		}
		s.press("Escape")
		if snap := s.typeKeys("cc -"); snap.Commit != "" || !snap.Bell || snap.Text() != "鹿鹿" {
			t.Fatalf("%s 沒有第五個字 %+v", preset, snap)
		}
		s.press("Escape")
		for i, k := range " '[]-\\^&*(" {
			s.typeKeys("fmex ")
			s.wantMenu("土雨一水", "殼穀轂嗀彀瞉縠觳豰鷇", "␣'[]-\\^&*(", 0)
			s.wantCommit(string(k), string([]rune("殼穀轂嗀彀瞉縠觳豰鷇")[i]))
		}
		s.typeKeys("cc ")
		s.wantCommit("!", "比！")
		// 還沒按空白時，單鍵標點先收下前面的字。
		s.typeKeys("cc")
		s.wantCommit("'", "比，")
		s.typeKeys("cc ")
		s.wantCommit("`", "比：")
		s.typeKeys("cc")
		s.wantCommit("KP5", "比5")
		// 只有一個字時空白就送。
		s.typeKeys("/ma")
		s.wantMenu("竹雨人", "眾", ".", 0)
		s.wantCommit(" ", "眾")
	}
}

func TestDayiPunctuation(t *testing.T) {
	marks, places := "，。？、；：", "號路街鄉鎮巷"
	for _, preset := range quickPresets {
		s, address := builtinSession(t, "dayi", preset, 0), builtinSession(t, "dayi", preset, ipcDayiAddress|ipcAllHalf|ipcShiftHalf)
		for i, k := range "'[]-\\`" {
			s.wantCommit(string(k), string([]rune(marks)[i]))
			address.wantCommit(string(k), string([]rune(places)[i]))
			if info := s.engine.openKind("dayi").Info["idle_keys"]; !strings.ContainsRune(info, k) {
				t.Errorf("%s 沒在打字時不收 %q：%q", preset, k, info)
			}
		}
		// 所有符號鍵打半形時，單鍵標點交還給應用程式。
		half := builtinSession(t, "dayi", preset, ipcAllHalf|ipcShiftHalf)
		if snap := half.key("'"); snap.Commit == "，" {
			t.Errorf("%s 打半形時送出 %q", preset, snap.Commit)
		}
		// 打半形時 ` 開符號選單，標著空白鍵的那一個用空白選得到。微軟的 ` 是標點的前綴，沒有選單。
		if half.key("`"); preset != "microsoft" {
			if c := half.last.Candidates; c == nil || c.Items[0].Key != "␣" {
				t.Fatalf("%s 的符號選單 %+v", preset, c)
			}
			half.wantCommit(" ", half.last.Candidates.Items[0].Text)
		}
		// = 後面的鍵是符號，不是選字鍵。
		s.typeKeys("=")
		s.wantMenu("=", "。，「」！、？『』（", "..........", -1)
		s.key(",")
		s.wantMenu("=,", "，、‘’“”〃〝〞", "␣'[]-\\^&*", 0)
		s.wantCommit("'", "、")
		s.typeKeys("=[")
		s.wantCommit(" ", "【")
		s.typeKeys("=A")
		s.wantMenu("=A", "Ａａ⒜ⓐⒶ", "␣'[]-", 0)
		s.key(proto.KeyBackspace)
		s.wantMenu("=", "。，「」！、？『』（", "..........", -1)
		s.key(" ")
		s.wantMenu("=", "。，「」！、？『』（", "␣'[]-\\^&*(", 0)
		s.wantCommit("[", "「")
		s.typeKeys("=;")
		if snap := s.key("a"); snap.Commit != "；" || snap.Text() != "人" {
			t.Errorf("符號後接著打：送出 %q、組字 %q", snap.Commit, snap.Text())
		}
		s.press("Escape")
		s.typeKeys(",m")
		s.wantCommit(" ", "，")
	}
}

// = 後面的可見字元都有符號，空白選符號，所以 = 之後按 Tab 開 Emoji 選單、按 Shift＋Tab 開符號選單。
func TestDayiPalettes(t *testing.T) {
	const labels, symbols = "␣'[]-\\^&*(", "。，「」！、？『』（"
	menu := func(s *sessionBox, kind string) []string {
		t.Helper()
		c := s.last.Candidates
		if c == nil || c.Kind != kind || c.Highlight != 0 || s.last.Text() != "" || s.last.Commit != "" || !s.last.Handled {
			t.Fatalf("應開 %q 選單：組字 %q、送出 %q、候選 %+v", kind, s.last.Text(), s.last.Commit, c)
		}
		got := ""
		for _, it := range c.Items {
			got += it.Key
		}
		if !strings.HasPrefix(labels, got) {
			t.Fatalf("選字鍵標籤 %q", got)
		}
		return itemTexts(s.last)
	}
	idle := func(s *sessionBox, why string) {
		t.Helper()
		if s.last.Text() != "" || s.last.Commit != "" || s.last.Candidates != nil || s.composing() {
			t.Fatalf("%s：組字 %q、送出 %q、候選 %+v", why, s.last.Text(), s.last.Commit, s.last.Candidates)
		}
		// 沒有留下半個碼，接著打的是新的字。
		s.typeKeys("/ma")
		s.wantCommit(" ", "眾")
	}
	// 只在 Tab 真的能開 Emoji 選單時提示。
	title := func(s *sessionBox, want string) {
		t.Helper()
		if c := s.last.Candidates; c == nil || c.Title != want || c.Kind != "" {
			t.Fatalf("組字 %q 的標題應為 %q：%+v", s.last.Text(), want, c)
		}
	}
	for _, preset := range quickPresets {
		hint := map[bool]string{true: "Tab → Emoji"}[preset == "0c"]
		for _, before := range []string{"=", "= "} { // 按空白開始選符號之後也一樣
			s := builtinSession(t, "dayi", preset, 0)
			s.typeKeys(before)
			title(s, hint)
			s.press("Escape")
			opens := []string{"Tab", "BackTab"}
			if preset == "0c" {
				s.typeKeys(before)
				s.key("Tab")
				if got := menu(s, "emoji"); got[0] != "=" || got[1] != "😀" {
					t.Fatalf("Emoji 選單 %q", got)
				}
				s.key("Tab")
				s.wantCommit("'", menu(s, "kaomoji")[1])
				s.typeKeys(before)
				s.press("Tab", "Tab", "BackTab")
				menu(s, "emoji")
				s.wantCommit(" ", "=")
				s.typeKeys(before)
				s.press("Tab", "Right")
				s.wantCommit(proto.KeyEnter, "😀")
				// 選單裡再按一次 = 打出等號。
				s.typeKeys(before)
				s.key("Tab")
				s.wantCommit("=", "=")
			} else { // 其他操作習慣預設關掉 Emoji 選單，Tab 照舊沒有動作
				keys, highlight := "..........", -1
				if before != "=" {
					keys, highlight = labels, 0
				}
				s.typeKeys(before)
				s.key("Tab")
				s.wantMenu("=", symbols, keys, highlight)
				s.press("Escape")
				opens = opens[1:]
			}
			for _, open := range opens {
				for _, k := range []string{"Escape", "Backspace"} {
					s.typeKeys(before)
					s.press(open, k)
					idle(s, open+" 之後按 "+k)
				}
			}
			s.typeKeys(before)
			s.key("BackTab")
			first := menu(s, "")[0]
			s.key("Tab")
			menu(s, "")
			s.key("BackTab")
			s.wantCommit(" ", first)
			s.typeKeys("cc")
			s.key(" ")
			s.wantCommit("'", "麀")
		}
	}

	// 符號都照舊，其他碼後面的 Tab 沒有動作。
	s := builtinSession(t, "dayi", "0c", 0)
	s.typeKeys("==")
	s.wantMenu("==", "＝≠≒≡≈", "␣'[]-", 0)
	title(s, "")
	s.key("Tab")
	s.wantMenu("==", "＝≠≒≡≈", "␣'[]-", 0)
	s.press("Backspace")
	title(s, "Tab → Emoji")
	s.press("Escape")
	for _, k := range []string{"Tab", "BackTab"} {
		if snap := s.key(k); snap.Handled || snap.Candidates != nil {
			t.Errorf("沒在打字時按 %s：%+v", k, snap)
		}
		s.typeKeys("c")
		title(s, "")
		before := itemTexts(s.last)
		if snap := s.key(k); snap.Commit != "" || !slices.Equal(itemTexts(snap), before) {
			t.Errorf("打到一半按 %s：%+v", k, snap)
		}
		s.press("Escape")
	}

	s = builtinSession(t, "dayi", "0c", ipcHideEquals)
	s.typeKeys("=")
	s.key("Tab")
	if got := menu(s, "emoji"); got[0] != "😀" {
		t.Errorf("= 不放第一項時 %q", got)
	}
	s.press("Escape")
	// 密碼欄不開 Emoji 選單。
	s.send(proto.Request{Type: proto.Key, Key: "=", Private: true})
	s.send(proto.Request{Type: proto.Key, Key: "Tab", Private: true})
	s.wantMenu("=", symbols, "..........", -1)
	title(s, "")
}

// 大易同一鍵送出前字並開啟符號表時，私密欄位仍須隱藏 Emoji 提示。
func TestDayiPrivateAfterSelection(t *testing.T) {
	// 只需要一組同碼字與符號，未附大易碼表的版本也能跑這個案例。
	tab, err := zigen.Dayi([]byte("cc\t比 麀\n"), []byte("=\t＝\n=,\t，\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := tab.Encode()
	if err != nil {
		t.Fatal(err)
	}
	data := quickPack(t, quickWords())
	if err := os.WriteFile(filepath.Join(data, "zigen", "dayi.bin"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	e := connectEngine(t, startUserIPC(t, data, 0, filepath.Join(t.TempDir(), "user.json")))
	for _, private := range []bool{false, true} {
		s := &sessionBox{engine: e, id: e.openKind("dayi").Session}
		for _, k := range []string{"c", "c", " ", "="} {
			s.send(proto.Request{Type: proto.Key, Key: k, Private: private})
		}
		want := "Tab → Emoji"
		if private {
			want = ""
		}
		if c := s.last.Candidates; s.last.Commit != "比" || c == nil || c.Title != want {
			t.Errorf("私密 %v，送出 %q，候選 %+v，預期提示 %q", private, s.last.Commit, c, want)
		}
	}
}

// 選到一半離開輸入框、切英文，或外殼關掉候選窗，送的是畫面上反白的字。
func TestBuiltinTableSendsHighlighted(t *testing.T) {
	leave := map[string]func(*sessionBox) proto.Snapshot{
		"失焦":  func(s *sessionBox) proto.Snapshot { return s.send(proto.Request{Type: proto.Commit}) },
		"切英文": func(s *sessionBox) proto.Snapshot { return s.send(proto.Request{Type: proto.Toggle}) },
		"標點":  func(s *sessionBox) proto.Snapshot { return s.key("!") },
	}
	for _, c := range []struct{ kind, code, keys, want string }{
		{"array", "caf", "", "汗"}, {"array", "caf", " ", "汗"}, {"array", "caf", " Down", "汙"},
		{"array", "....i", "  ", "𢼫"}, {"array", "w1", "Down", "、"},
		{"dayi", "cc", " Down", "麀"}, {"dayi", "=", " Down", "，"},
	} {
		for name, leave := range leave {
			s := builtinSession(t, c.kind, "0c", 0)
			s.typeKeys(c.code)
			spaces := len(c.keys) - len(strings.TrimLeft(c.keys, " "))
			for range spaces {
				s.key(" ")
			}
			if k := c.keys[spaces:]; k != "" {
				s.key(k)
			}
			if snap := leave(s); strings.TrimSuffix(snap.Commit, "！") != c.want {
				t.Errorf("%s %s%q %s：送出 %q，應為 %q", c.kind, c.code, c.keys, name, snap.Commit, c.want)
			}
		}
		s := builtinSession(t, c.kind, "0c", 0)
		s.typeKeys(c.code)
		s.send(proto.Request{Type: proto.Close})
		if snap := s.send(proto.Request{Type: proto.Commit}); []rune(snap.Commit)[0] < 0x2000 {
			t.Errorf("%s %s：候選窗關掉後送出 %q", c.kind, c.code, snap.Commit)
		}
	}
}

// w3 的第十九個符號是「□」，不是簡碼的空格。
func TestArraySquareSymbol(t *testing.T) {
	s := builtinSession(t, "array", "0c", 0)
	for key, want := range map[string]string{"9": "□", "0": "■"} {
		s.typeKeys("w3")
		s.key(" ")
		s.wantCommit(key, want)
	}
}

// 取消組字後，數字鍵盤的數字交還給應用程式。
func TestArrayKeypadAfterCancel(t *testing.T) {
	s := builtinSession(t, "array", "0c", 0)
	for _, code := range []string{"a", "caf"} {
		s.typeKeys(code)
		s.send(proto.Request{Type: proto.Cancel})
		for range 2 {
			if snap := s.key("KP1"); snap.Handled || snap.Bell || snap.Commit != "" {
				t.Fatalf("取消 %s 之後的數字鍵盤 %+v", code, snap)
			}
		}
	}
}

// 猜不到字的碼後面按數字：響鈴，碼留著，接著打的字根從新的碼開始。
func TestArrayDigitAfterWrongCode(t *testing.T) {
	s := builtinSession(t, "array", "0c", 0)
	s.typeKeys("m,hua")
	before := s.key(" ")
	if before.Candidates != nil || !before.Bell {
		t.Fatalf("m,hua 有猜測，換一個碼測：%q", itemTexts(before))
	}
	for range 2 {
		if snap := s.key("7"); !snap.Bell || snap.Text() != before.Text() || snap.Commit != "" {
			t.Fatalf("按數字後組字 %q、送出 %q", snap.Text(), snap.Commit)
		}
	}
	s.typeKeys("caf")
	s.wantMenu("3v1-4-", "汗汙汧", "123", -1)
}

// 還沒按空白就翻頁，直接到第二頁；方向鍵先反白第一個字。
func TestArrayPagesBeforeSpace(t *testing.T) {
	s := builtinSession(t, "array", "0c", 0)
	const first, second = "彡犭夂攵乑夊爫㐅㸚𠂆", "𢼫𧰨𫜵𰀪"
	for key, page := range map[string]string{"PageDown": second, "PageUp": second, "Right": second, "Left": second, "Down": first, "Up": first} {
		s.typeKeys("....i")
		s.wantMenu("9v9v9v9v8^", first, "1234567890", -1)
		s.key(key)
		if got := strings.Join(itemTexts(s.last), ""); got != page || s.last.Candidates.Highlight != 0 {
			t.Errorf("%s 之後 %q、反白 %d", key, got, s.last.Candidates.Highlight)
		}
		s.press("Escape")
	}
}

// 隨便按也不會當掉，放開後還能正常打字。
func TestBuiltinTablesSurviveRandomKeys(t *testing.T) {
	keys := strings.Fields("1 2 0 9 KP1 KP+ Left Right Home End Down Up PageDown PageUp Backspace Delete Escape Enter Tab BackTab ShiftLeft ShiftRight ShiftDelete ShiftBackspace ShiftSpace , [ . A ` = ? ' ] - \\ ^ ( w")
	for i, preset := range quickPresets {
		for _, kind := range []string{"array", "dayi"} {
			s := builtinSession(t, kind, preset, ipcAutocomplete)
			r := rand.New(rand.NewPCG(7, uint64(i)))
			for range 3000 {
				switch x := r.IntN(100); {
				case x < 55:
					s.key(string("abcfw.,/xmeg1="[r.IntN(14)]))
				case x < 75:
					s.key(" ")
				case x < 95:
					s.key(keys[r.IntN(len(keys))])
				case x < 97:
					s.send(proto.Request{Type: proto.Select, Index: r.IntN(8)})
				case x < 98:
					s.send(proto.Request{Type: proto.Candidates})
				case x < 99:
					s.send(proto.Request{Type: proto.Commit})
				default:
					s.send(proto.Request{Type: proto.Toggle})
				}
			}
			s.send(proto.Request{Type: proto.Cancel})
			s.send(proto.Request{Type: proto.Mode})
			if kind == "array" {
				s.typeKeys("caf ")
				s.wantCommit("2", "汙")
			} else {
				s.typeKeys("cc ")
				s.wantCommit("'", "麀")
			}
		}
	}
}

// 使用者自己的碼表不能改變打法：寫了內建碼表的欄位也照原本的。
func TestImportedTableKeepsItsBehavior(t *testing.T) {
	e, user := tableEngine(t, "0c", 0)
	b, err := tables.Builtin{Kind: "table", SelectionKeys: "1234567890", Rows: [][2]string{{"ab", "明"}, {"ab", "朋"}},
		Behavior: tables.Behavior{Space: "list", Direct: "x"}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(filepath.Dir(user), "tables"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(user), "tables", "table.bin"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &sessionBox{engine: e, id: e.openKind("table").Session}
	if snap := s.typeKeys("ab"); !slices.Equal(itemTexts(snap), []string{"明", "朋"}) || snap.Candidates.Highlight != 0 {
		t.Errorf("候選 %+v", snap.Candidates)
	}
	s.wantCommit(" ", "明")
}

// 先用可解析但內容不符的個人碼表，再換成清單指定的版本。同一個引擎不用重啟。
func TestDayiDownloaded(t *testing.T) {
	data := quickPack(t, quickWords())
	base := t.TempDir()
	e := connectEngine(t, startUserIPC(t, data, 0, filepath.Join(base, "user.json")))
	refuse := func() {
		t.Helper()
		if r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpOpen, Kind: "dayi"}); r.OK {
			t.Fatalf("不應開啟大易：%+v", r)
		}
	}
	encode := func(words string) []byte {
		tab, err := zigen.Dayi([]byte("cc\t"+words+"\n"), []byte("=a\t，\n"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := tab.Encode()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	valid := encode("比 麀")
	if err := tables.Save(base, "dayi", valid); err != nil {
		t.Fatal(err)
	}
	refuse()
	if err := tables.Save(base, "dayi", encode("比 庀")); err != nil {
		t.Fatal(err)
	}
	manifest := `{"format":1,"dayi_download_sha256":"` + englishpack.Sum(valid) + `"}`
	if err := os.WriteFile(filepath.Join(data, "zigen", "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	refuse()
	if err := tables.Save(base, "dayi", valid); err != nil {
		t.Fatal(err)
	}
	s := &sessionBox{engine: e, id: e.openKind("dayi").Session}
	s.typeKeys("cc ")
	s.wantMenu("鹿鹿", "比麀", "␣'", 0)
	s.wantCommit("'", "麀")
}
