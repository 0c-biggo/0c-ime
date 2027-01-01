//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/symbols"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// Shift＋' 開符號選單（全鍵面通用）與 symbols.txt 自訂；與 Go 核心同一組案例。
// style bits 的高位（testdata/ipc.c）：1=只有 Shift＋'、2=只有反引號。
const (
	ipcSymbolMenuShift    = 1 << 20
	ipcSymbolMenuBacktick = 2 << 20
)

func symbolMenuBox(t *testing.T, bits int) *sessionBox {
	t.Helper()
	p := basicStyle()
	data := sessionData(t, sessiontest.Basic)
	user := filepath.Join(t.TempDir(), "user.json")
	e := connectEngine(t, startStyledIPC(t, data, ipcNoErrorHint, user, p, styleBits(p.Behavior, ipcNoErrorHint)|bits))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

func TestShiftApostropheOpensSymbolMenuAllLayouts(t *testing.T) {
	boxes := map[string]*sessionBox{
		"standard": newSession(t),
		"eten":     openBox(t, sessiontest.ETen, ipcEtenLayout),
		"hsu":      openBox(t, sessiontest.Hsu, ipcHsuLayout),
		"pinyin":   openBox(t, sessiontest.Pinyin, ipcPinyinLayout),
		"xiaohe":   openBox(t, sessiontest.Pinyin, ipcXiaoheLayout),
	}
	want := []string{"；", "←", "→", "↑", "↓", "↖", "↗", "↘", "↙"}
	if !slices.Equal(symbols.Common.Items, want) {
		t.Fatalf("Go 常用頁與案例不一致：%q", symbols.Common.Items)
	}
	for name, s := range boxes {
		snap := s.key("\"")
		if !snap.Handled || symbolTab(s) != "常用" || snap.Candidates.Title != "常用 · Tab → 標點" {
			t.Fatalf("%s：Shift＋' 應開常用頁：%q %+v", name, symbolTab(s), snap.Candidates)
		}
		if got := itemTexts(snap); !slices.Equal(got, want) {
			t.Fatalf("%s：常用頁項目 %q，應為 %q", name, got, want)
		}
		if snap = s.key("1"); snap.Text() != "；" || snap.Commit != "" || snap.Candidates != nil {
			t.Fatalf("%s：按 1 選「；」：%+v", name, snap)
		}
		s.key("\"")
		if snap = s.key("2"); snap.Text() != "；←" {
			t.Fatalf("%s：按 2 選「←」：%q", name, snap.Text())
		}
		s.key("\"")
		if snap = s.key(proto.KeyTab); symbolTab(s) != "標點" {
			t.Fatalf("%s：Tab 到標點：%q", name, symbolTab(s))
		}
		if snap = s.key(proto.KeyBackTab); symbolTab(s) != "常用" {
			t.Fatalf("%s：Shift＋Tab 回常用：%q", name, symbolTab(s))
		}
		s.key(proto.KeyEscape)
		s.key(proto.KeyEnter)
	}
}

// 未按 Shift 的 ' 照原定義；英文模式 Shift＋' 打雙引號。
func TestApostropheAndEnglishUnchanged(t *testing.T) {
	s := newSession(t)
	if snap := s.key("'"); snap.Text() != "、" || snap.Candidates != nil {
		t.Fatalf("標準 ' 是頓號：%+v", snap)
	}
	s = openBox(t, sessiontest.ETen, ipcEtenLayout)
	if snap := s.key("'"); snap.Text() != "ㄘ" || snap.Candidates != nil {
		t.Fatalf("倚天 ' 是 ㄘ：%+v", snap)
	}
	s = newSession(t)
	s.send(proto.Request{Type: proto.Mode, On: true})
	if snap := s.key("\""); snap.Candidates != nil || snap.Handled && snap.Commit != "\"" {
		t.Fatalf("英文模式 Shift＋' 是雙引號：%q %+v", snap.Commit, snap.Candidates)
	}
}

// 衝突習慣保留原行為、不觸發選單。
func TestShiftApostropheConflictsKeepOriginal(t *testing.T) {
	// 微軟標點習慣：半形 " 原字元（沒組字交還），反引號前導打全形「＂」。
	s := styleBox(t, "microsoft", 0)
	if snap := s.key("\""); snap.Candidates != nil || snap.Handled && snap.Text()+snap.Commit != "\"" {
		t.Fatalf("微軟習慣 Shift＋'：%q %q %+v", snap.Text(), snap.Commit, snap.Candidates)
	}
	s.key("`")
	if snap := s.key("\""); snap.Candidates != nil || snap.Text() != "＂" {
		t.Fatalf("微軟前導 Shift＋' 是全形雙引號：%q %+v", snap.Text(), snap.Candidates)
	}
	// Shift＋符號打半形：標準排列打半形分號。
	s = openBox(t, sessiontest.Basic, ipcShiftHalf)
	if snap := s.key("\""); snap.Candidates != nil || snap.Commit != ";" {
		t.Fatalf("Shift＋符號打半形：%+v", snap)
	}
	// 所有符號鍵打半形：沒組字交還，組字中打鍵帽字元。
	s = openBox(t, sessiontest.Basic, ipcShiftHalf|ipcAllHalf)
	if snap := s.key("\""); snap.Candidates != nil || snap.Handled {
		t.Fatalf("所有符號鍵打半形沒組字交還：%+v", snap)
	}
	s.reading("ㄨㄛˇ")
	if snap := s.key("\""); snap.Candidates != nil || snap.Text() != "我\"" {
		t.Fatalf("所有符號鍵打半形組字中：%q %+v", snap.Text(), snap.Candidates)
	}
	// 全形模式：照舊打「；」。
	s = styleBox(t, "chewing", 0)
	s.key(proto.KeyShiftSpace)
	if snap := s.key("\""); snap.Candidates != nil || snap.Text() != "；" && snap.Commit != "；" {
		t.Fatalf("全形模式 Shift＋'：%q %q %+v", snap.Text(), snap.Commit, snap.Candidates)
	}
}

// 組字中 Shift＋' 同反引號入口：未打完的注音保留，選了才換掉；Esc 保留。
func TestShiftApostropheWhileComposing(t *testing.T) {
	s := newSession(t)
	s.reading("ㄨㄛˇ")
	s.key("j") // ㄨ 未完成
	snap := s.key("\"")
	if symbolTab(s) != "常用" {
		t.Fatalf("組字中開常用頁：%q %+v", symbolTab(s), snap.Candidates)
	}
	if snap = s.key(proto.KeyEscape); snap.Text() != "我ㄨ" || snap.Candidates != nil {
		t.Fatalf("Esc 保留未完成的注音：%q", snap.Text())
	}
	s.key("\"")
	if snap = s.key("3"); snap.Text() != "我→" {
		t.Fatalf("選取替換未完成的注音：%q", snap.Text())
	}
}

// symbol_menu_key 三值：被關掉的入口照原行為，info 回報設定值，閒置鍵同步。
func TestSymbolMenuKeySetting(t *testing.T) {
	s := symbolMenuBox(t, ipcSymbolMenuShift)
	if got := s.engine.info()["symbol_menu_key"]; got != "shift_apostrophe" {
		t.Fatalf("info symbol_menu_key=%q", got)
	}
	if idle := s.engine.info()["idle_keys"]; strings.Contains(idle, "`") {
		t.Fatalf("只有 Shift＋' 時閒置鍵不列反引號：%q", idle)
	}
	if snap := s.key("`"); snap.Handled || snap.Candidates != nil {
		t.Fatalf("只有 Shift＋' 時反引號交還：%+v", snap)
	}
	s.reading("ㄨㄛˇ")
	if snap := s.key("`"); snap.Candidates != nil || snap.Text() != "我`" {
		t.Fatalf("組字中反引號插字面：%q %+v", snap.Text(), snap.Candidates)
	}
	s.key(proto.KeyEnter)
	s.key("\"")
	if symbolTab(s) != "常用" {
		t.Fatalf("只有 Shift＋' 時 Shift＋' 開選單：%q", symbolTab(s))
	}

	s = symbolMenuBox(t, ipcSymbolMenuBacktick)
	if got := s.engine.info()["symbol_menu_key"]; got != "backtick" {
		t.Fatalf("info symbol_menu_key=%q", got)
	}
	if snap := s.key("\""); snap.Candidates != nil || snap.Text() != "；" {
		t.Fatalf("只有反引號時 Shift＋' 打「；」：%q %+v", snap.Text(), snap.Candidates)
	}
	s.key("`")
	if symbolTab(s) != "標點" {
		t.Fatalf("只有反引號時反引號開選單：%q", symbolTab(s))
	}

	s = newSession(t)
	if got := s.engine.info()["symbol_menu_key"]; got != "both" {
		t.Fatalf("預設 info symbol_menu_key=%q", got)
	}
	if idle := s.engine.info()["idle_keys"]; !strings.Contains(idle, "`") || !strings.Contains(idle, "\"") {
		t.Fatalf("預設閒置鍵含反引號與雙引號：%q", idle)
	}
}

func writeSymbols(t *testing.T, s *sessionBox, content string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(s.engine.user), "symbols.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// symbols.txt 自訂：分類與項目照檔案順序，兩個入口共用；慣用詞句整串插入、不進最近；
// 改檔下次開表生效；壞檔、空白檔、缺檔退回內建目錄。
func TestCustomSymbolsFile(t *testing.T) {
	s := newSession(t)
	// 缺檔：內建常用頁。
	if snap := s.key("\""); symbolTab(s) != "常用" || itemTexts(snap)[0] != "；" {
		t.Fatalf("缺檔退回內建：%q %q", symbolTab(s), itemTexts(snap))
	}
	s.key(proto.KeyEscape)
	writeSymbols(t, s, "我的: ← ；\n慣用: 電話　0912-345-678\n")
	snap := s.key("\"")
	if symbolTab(s) != "我的" || snap.Candidates.Title != "我的 · Tab → 慣用" || itemTexts(snap)[0] != "←" {
		t.Fatalf("自訂第一頁照檔案：%q %+v %q", symbolTab(s), snap.Candidates, itemTexts(snap))
	}
	if snap = s.key("1"); snap.Text() != "←" {
		t.Fatalf("自訂順序第一顆是 ←：%q", snap.Text())
	}
	// 反引號入口同一張表：剛選的 ← 進了最近，先從最近開。
	snap = s.key("`")
	if symbolTab(s) != "最近" || snap.Candidates.Title != "最近 · Tab → 我的" {
		t.Fatalf("反引號共用自訂表：%q %+v", symbolTab(s), snap.Candidates)
	}
	s.press(proto.KeyTab, proto.KeyTab)
	if snap = s.key("1"); snap.Text() != "←電話　0912-345-678" {
		t.Fatalf("慣用詞句整串插入：%q", snap.Text())
	}
	if got := symbolStore(s).SymbolRecent; !slices.Equal(got, []string{"←"}) {
		t.Fatalf("只有目錄符號進最近，慣用詞句不進：%v", got)
	}
	// 改檔下次開表生效。
	writeSymbols(t, s, "新頁: ★\n")
	if snap = s.key("\""); symbolTab(s) != "新頁" || itemTexts(snap)[0] != "★" {
		t.Fatalf("改檔生效：%q %q", symbolTab(s), itemTexts(snap))
	}
	s.key(proto.KeyEscape)
	// 壞檔退回內建目錄。
	writeSymbols(t, s, "這行沒有冒號\n")
	if snap = s.key("\""); symbolTab(s) != "常用" || itemTexts(snap)[0] != "；" {
		t.Fatalf("壞檔退回內建：%q %q", symbolTab(s), itemTexts(snap))
	}
	s.key(proto.KeyEscape)
	// 空白檔同壞檔。
	writeSymbols(t, s, "\n# 只有註解\n")
	if snap = s.key("\""); symbolTab(s) != "常用" {
		t.Fatalf("空白檔退回內建：%q", symbolTab(s))
	}
	s.key(proto.KeyEscape)
	// 全形空白不切分、半形空格切分（與 Go 解析同一組案例）。
	writeSymbols(t, s, "慣用: 電話　0912 地址 台北\n")
	snap = s.key("\"")
	if got := itemTexts(snap); !slices.Equal(got, []string{"電話　0912", "地址", "台北"}) {
		t.Fatalf("空白切分規則：%q", got)
	}
	s.key(proto.KeyEscape)
}

// 自訂項目太長時顯示截斷，選取插入完整內容。
func TestCustomSymbolLongItemDisplay(t *testing.T) {
	s := newSession(t)
	long := strings.Repeat("字", 30)
	writeSymbols(t, s, "慣用: "+long+"\n")
	snap := s.key("\"")
	if got := itemTexts(snap)[0]; got != strings.Repeat("字", 23)+"…" {
		t.Fatalf("長項目顯示截斷：%q", got)
	}
	if snap = s.key("1"); snap.Text() != long {
		t.Fatalf("選取插入完整內容：%q", snap.Text())
	}
}

// ↑ 在符號上開選單：自訂檔生效時定位到自訂分類，不在表裡的符號不開。
func TestUpOpensCustomSymbolTab(t *testing.T) {
	s := newSession(t)
	writeSymbols(t, s, "我的: ← ；\n")
	s.reading("ㄨㄛˇ")
	s.press("\"", "1") // 選 ←
	snap := s.key(proto.KeyUp)
	if symbolTab(s) != "我的" || snap.Candidates.Items[snap.Candidates.Highlight].Text != "←" {
		t.Fatalf("↑ 定位到自訂分類：%q %+v", symbolTab(s), snap.Candidates)
	}
	s.key(proto.KeyEscape)
	s.key("<") // ，不在自訂表裡
	if snap = s.key(proto.KeyUp); snap.Candidates != nil {
		t.Fatalf("不在自訂表裡的符號 ↑ 不開選單：%+v", snap.Candidates)
	}
}
