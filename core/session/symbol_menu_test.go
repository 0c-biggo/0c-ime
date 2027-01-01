package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/symbols"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// symbolsLoader 是宿主讀檔的接法：symbols.txt 與個人檔同層，開選單時重讀。
func symbolsLoader(userStore string) func() SymbolFile {
	return func() SymbolFile {
		data, stamp, present := settings.SymbolsFile(userStore)
		return SymbolFile{Data: data, Stamp: stamp, Present: present}
	}
}

func menuItems(snap proto.Snapshot) []string {
	if snap.Candidates == nil {
		return nil
	}
	out := make([]string, len(snap.Candidates.Items))
	for i, item := range snap.Candidates.Items {
		out[i] = item.Text
	}
	return out
}

// Shift＋' 全鍵面通用開符號選單：第一頁「常用」，原始定義的「；」第一顆，後面是方向鍵符號；
// Tab 照舊換分類，頭尾相接。未按 Shift 的 ' 照各排列原定義。
func TestShiftApostropheOpensSymbolMenuAllLayouts(t *testing.T) {
	for _, l := range []layout.Layout{layout.Standard, layout.ETen, layout.Hsu, layout.Pinyin, layout.Xiaohe} {
		s := newSession()
		s.SetLayout(l)
		snap := key(s, "\"")
		if !snap.Handled || snap.Candidates == nil || snap.Candidates.Title != "常用 · Tab → 標點" {
			t.Fatalf("%s：Shift＋' 應開常用頁：%+v", l.Name(), snap.Candidates)
		}
		want := []string{"；", "←", "→", "↑", "↓", "↖", "↗", "↘", "↙"}
		got := menuItems(snap)
		if len(got) != len(want) {
			t.Fatalf("%s：常用頁項目 %q", l.Name(), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s：常用頁第 %d 顆 %q，應為 %q", l.Name(), i+1, got[i], want[i])
			}
		}
		// 數字鍵照位置選：1 是「；」，2 是「←」。
		if snap = key(s, "1"); snap.Text() != "；" || snap.Commit != "" || snap.Candidates != nil {
			t.Fatalf("%s：按 1 選「；」：%+v", l.Name(), snap)
		}
		key(s, "\"")
		if snap = key(s, "2"); snap.Text() != "；←" {
			t.Fatalf("%s：按 2 選「←」：%q", l.Name(), snap.Text())
		}
		// Tab 換分類、Shift＋Tab 往前，常用頁也在循環裡。
		key(s, "\"")
		if snap = key(s, proto.KeyTab); snap.Candidates.Title != "標點 · Tab → 括號引號" {
			t.Fatalf("%s：Tab 到標點：%+v", l.Name(), snap.Candidates)
		}
		if snap = key(s, proto.KeyBackTab); snap.Candidates.Title != "常用 · Tab → 標點" {
			t.Fatalf("%s：Shift＋Tab 回常用：%+v", l.Name(), snap.Candidates)
		}
		key(s, proto.KeyEscape)
	}
}

// 未按 Shift 的 ' 照原定義：標準與許氏是頓號、倚天是 ㄘ、拼音是隔音符號。
func TestApostropheUnchanged(t *testing.T) {
	s := newSession()
	if snap := key(s, "'"); snap.Text() != "、" || snap.Candidates != nil {
		t.Fatalf("標準 ' 是頓號：%+v", snap)
	}
	s = newSession()
	s.SetLayout(layout.Hsu)
	if snap := key(s, "'"); snap.Text() != "、" || snap.Candidates != nil {
		t.Fatalf("許氏 ' 是頓號：%+v", snap)
	}
	s = newSession()
	s.SetLayout(layout.ETen)
	if snap := key(s, "'"); snap.Text() != "ㄘ" || snap.Candidates != nil {
		t.Fatalf("倚天 ' 是 ㄘ：%+v", snap)
	}
	s = newSession()
	s.SetLayout(layout.Pinyin)
	key(s, "x")
	key(s, "i")
	if snap := key(s, "'"); snap.Candidates != nil || !strings.Contains(snap.Text(), "'") {
		t.Fatalf("拼音 ' 是隔音符號：%q %+v", snap.Text(), snap.Candidates)
	}
}

// 衝突習慣保留原行為、不觸發選單：微軟標點習慣、Shift＋符號打半形、所有符號鍵打半形、
// 全形模式、英文模式。
func TestShiftApostropheConflictsKeepOriginal(t *testing.T) {
	// 微軟標點習慣：半形 " 原字元。
	s := newSession()
	p, _ := inputstyle.Get("microsoft")
	s.InputStyle = p.Rules
	if snap := key(s, "\""); snap.Candidates != nil || snap.Handled && snap.Text()+snap.Commit != "\"" {
		t.Fatalf("微軟習慣 Shift＋' 是半形雙引號（沒組字交還應用程式）：%q %q %+v", snap.Text(), snap.Commit, snap.Candidates)
	}
	// 微軟反引號前導：` 之後 Shift＋' 打全形「＂」。
	s = newSession()
	s.InputStyle = p.Rules
	key(s, "`")
	if snap := key(s, "\""); snap.Candidates != nil || snap.Text() != "＂" {
		t.Fatalf("微軟前導 Shift＋' 是全形雙引號：%q %+v", snap.Text(), snap.Candidates)
	}
	// Shift＋符號打半形：標準排列 Shift＋' 打半形分號（；的半形），不開選單。
	s = newSession()
	s.ShiftSymbolHalfwidth = true
	if snap := key(s, "\""); snap.Candidates != nil || snap.Commit != ";" {
		t.Fatalf("Shift＋符號打半形沒組字送出半形分號：%+v", snap)
	}
	typeSyl(s, "ㄨㄛˇ")
	if snap := key(s, "\""); snap.Candidates != nil || snap.Text() != "我;" {
		t.Fatalf("Shift＋符號打半形：%q %+v", snap.Text(), snap.Candidates)
	}
	// 所有符號鍵打半形。
	s = newSession()
	s.ShiftSymbolHalfwidth = true
	s.AllSymbolsHalfwidth = true
	if snap := key(s, "\""); snap.Candidates != nil || snap.Handled {
		t.Fatalf("所有符號鍵打半形沒組字交還：%+v", snap)
	}
	typeSyl(s, "ㄨㄛˇ")
	if snap := key(s, "\""); snap.Candidates != nil || snap.Text() != "我\"" {
		t.Fatalf("所有符號鍵打半形：%q %+v", snap.Text(), snap.Candidates)
	}
	// 全形模式：照舊打「；」。
	s = newSession()
	s.InputStyle = p.Rules
	s.InputStyle.Punctuation = "0c"
	key(s, proto.KeyShiftSpace)
	if snap := key(s, "\""); snap.Candidates != nil || snap.Text() != "；" {
		t.Fatalf("全形模式 Shift＋' 是「；」：%q %+v", snap.Text(), snap.Candidates)
	}
	// 英文模式：打 "。
	s = newSession()
	s.Handle(proto.Request{Type: proto.Mode, On: true})
	if snap := key(s, "\""); snap.Candidates != nil || snap.Handled && snap.Commit != "\"" {
		t.Fatalf("英文模式 Shift＋' 是雙引號（沒組字交還應用程式）：%q %+v", snap.Commit, snap.Candidates)
	}
}

// 組字中 Shift＋' 同反引號入口：插在游標處，未打完的注音保留，選了才換掉；Esc 保留原注音。
func TestShiftApostropheWhileComposing(t *testing.T) {
	s := newSession()
	typeSyl(s, "ㄨㄛˇ")
	key(s, "j") // ㄨ 未完成
	snap := key(s, "\"")
	if snap.Candidates == nil || snap.Candidates.Title != "常用 · Tab → 標點" {
		t.Fatalf("組字中開常用頁：%+v", snap.Candidates)
	}
	if snap = key(s, proto.KeyEscape); snap.Text() != "我ㄨ" || snap.Candidates != nil {
		t.Fatalf("Esc 保留未完成的注音：%q", snap.Text())
	}
	key(s, "\"")
	if snap = key(s, "3"); snap.Text() != "我→" {
		t.Fatalf("選取替換未完成的注音：%q", snap.Text())
	}
}

// 反引號入口照舊：從最近或標點開，分頁不列常用頁；Shift＋' 不列最近頁。
func TestBacktickEntryUnchangedAndRecentExcludedFromShift(t *testing.T) {
	s := newSession()
	s.model.Store.SymbolRecent = []string{"※"}
	snap := key(s, "`")
	if snap.Candidates == nil || snap.Candidates.Title != "最近 · Tab → 標點" {
		t.Fatalf("反引號從最近開：%+v", snap.Candidates)
	}
	seen := map[string]bool{}
	for range len(symbols.Tabs) + 2 {
		seen[strings.Split(snap.Candidates.Title, " · ")[0]] = true
		snap = key(s, proto.KeyTab)
	}
	if seen["常用"] {
		t.Fatal("反引號分頁不列常用頁")
	}
	key(s, proto.KeyEscape)
	snap = key(s, "\"")
	seen = map[string]bool{}
	for range len(symbols.Tabs) + 2 {
		seen[strings.Split(snap.Candidates.Title, " · ")[0]] = true
		snap = key(s, proto.KeyTab)
	}
	if seen["最近"] || !seen["常用"] {
		t.Fatalf("Shift＋' 列常用不列最近：%v", seen)
	}
}

// symbol_menu_key 三值：被關掉的入口照原行為。
func TestSymbolMenuKeySetting(t *testing.T) {
	// 只有 Shift＋'：反引號沒組字交還、組字中插字面。
	s := newSession()
	s.SymbolMenuKey = "shift_apostrophe"
	if snap := key(s, "`"); snap.Handled || snap.Candidates != nil {
		t.Fatalf("只有 Shift＋' 時反引號交還應用程式：%+v", snap)
	}
	typeSyl(s, "ㄨㄛˇ")
	if snap := key(s, "`"); snap.Candidates != nil || snap.Text() != "我`" {
		t.Fatalf("組字中反引號插字面：%q %+v", snap.Text(), snap.Candidates)
	}
	s = newSession()
	s.SymbolMenuKey = "shift_apostrophe"
	if snap := key(s, "\""); snap.Candidates == nil {
		t.Fatal("只有 Shift＋' 時 Shift＋' 開選單")
	}
	// 只有反引號：Shift＋' 照舊打「；」。
	s = newSession()
	s.SymbolMenuKey = "backtick"
	if snap := key(s, "\""); snap.Candidates != nil || snap.Text() != "；" {
		t.Fatalf("只有反引號時 Shift＋' 打「；」：%q %+v", snap.Text(), snap.Candidates)
	}
	if snap := key(s, "`"); snap.Candidates == nil || snap.Candidates.Title != "標點 · Tab → 括號引號" {
		t.Fatalf("只有反引號時反引號開選單：%+v", snap.Candidates)
	}
	// both 與空字串：兩者都開。
	for _, value := range []string{"both", ""} {
		s = newSession()
		s.SymbolMenuKey = value
		if snap := key(s, "\""); snap.Candidates == nil {
			t.Fatalf("%q：Shift＋' 開選單", value)
		}
		key(s, proto.KeyEscape)
		if snap := key(s, "`"); snap.Candidates == nil {
			t.Fatalf("%q：反引號開選單", value)
		}
	}
}

// symbols.txt 自訂：分類與項目照檔案順序，兩個入口共用；慣用詞句整串插入、不進最近；
// 改檔下次開表生效；壞檔與缺檔退回內建目錄。
func TestCustomSymbolsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "symbols.txt")
	s := newSession()
	s.SymbolFile = symbolsLoader(filepath.Join(dir, "user.json"))
	// 缺檔：內建常用頁。
	if snap := key(s, "\""); snap.Candidates.Title != "常用 · Tab → 標點" {
		t.Fatalf("缺檔退回內建：%+v", snap.Candidates)
	}
	key(s, proto.KeyEscape)
	// 自訂檔：← 排第一，慣用詞句含全形空白。
	content := "我的: ← ；\n慣用: 電話　0912-345-678\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := key(s, "\"")
	if snap.Candidates.Title != "我的 · Tab → 慣用" || menuItems(snap)[0] != "←" {
		t.Fatalf("自訂第一頁照檔案：%+v %q", snap.Candidates, menuItems(snap))
	}
	if snap = key(s, "1"); snap.Text() != "←" {
		t.Fatalf("自訂順序第一顆是 ←：%q", snap.Text())
	}
	// 反引號入口同一張表：剛選的 ← 進了最近，先從最近開，Tab 之後是自訂分類。
	snap = key(s, "`")
	if snap.Candidates.Title != "最近 · Tab → 我的" {
		t.Fatalf("反引號共用自訂表：%+v", snap.Candidates)
	}
	key(s, proto.KeyTab)
	key(s, proto.KeyTab)
	if snap = key(s, "1"); snap.Text() != "←電話　0912-345-678" {
		t.Fatalf("慣用詞句整串插入：%q", snap.Text())
	}
	if len(s.model.Store.SymbolRecent) != 1 || s.model.Store.SymbolRecent[0] != "←" {
		t.Fatalf("只有目錄符號進最近，慣用詞句不進：%v", s.model.Store.SymbolRecent)
	}
	// 改檔下次開表生效（內容變了就重讀，不必重啟）。
	if err := os.WriteFile(path, []byte("新頁: ★\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if snap = key(s, "\""); snap.Candidates.Title != "新頁 · Tab → 新頁" || menuItems(snap)[0] != "★" {
		t.Fatalf("改檔生效：%+v %q", snap.Candidates, menuItems(snap))
	}
	key(s, proto.KeyEscape)
	// 壞檔退回內建目錄。
	if err := os.WriteFile(path, []byte("這行沒有冒號\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if snap = key(s, "\""); snap.Candidates.Title != "常用 · Tab → 標點" || menuItems(snap)[0] != "；" {
		t.Fatalf("壞檔退回內建：%+v %q", snap.Candidates, menuItems(snap))
	}
	key(s, proto.KeyEscape)
	// 空白檔同壞檔。
	if err := os.WriteFile(path, []byte("\n# 只有註解\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if snap = key(s, "\""); snap.Candidates.Title != "常用 · Tab → 標點" {
		t.Fatalf("空白檔退回內建：%+v", snap.Candidates)
	}
}

// 自訂項目太長時顯示截斷，選取插入完整內容。
func TestCustomSymbolLongItemDisplay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "symbols.txt")
	long := strings.Repeat("字", 30)
	if err := os.WriteFile(path, []byte("慣用: "+long+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSession()
	s.SymbolFile = symbolsLoader(filepath.Join(dir, "user.json"))
	snap := key(s, "\"")
	if got := menuItems(snap)[0]; got != strings.Repeat("字", 23)+"…" {
		t.Fatalf("長項目顯示截斷：%q", got)
	}
	if snap = key(s, "1"); snap.Text() != long {
		t.Fatalf("選取插入完整內容：%q", snap.Text())
	}
}

// ↑ 在符號上開選單：自訂檔生效時定位到自訂分類，不在表裡的符號不開。
func TestUpOpensCustomSymbolTab(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "symbols.txt")
	if err := os.WriteFile(path, []byte("我的: ← ；\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSession()
	s.SymbolFile = symbolsLoader(filepath.Join(dir, "user.json"))
	typeSyl(s, "ㄨㄛˇ")
	key(s, "\"")
	key(s, "1") // 選 ←
	snap := key(s, proto.KeyUp)
	if snap.Candidates == nil || snap.Candidates.Title != "我的 · Tab → 最近" ||
		snap.Candidates.Items[snap.Candidates.Highlight].Text != "←" {
		t.Fatalf("↑ 定位到自訂分類：%+v", snap.Candidates)
	}
	key(s, proto.KeyEscape)
	key(s, "<") // ，不在自訂表裡
	if snap = key(s, proto.KeyUp); snap.Candidates != nil {
		t.Fatalf("不在自訂表裡的符號 ↑ 不開選單：%+v", snap.Candidates)
	}
}

// 分號鍵本身照舊：許氏與拼音直接打「；」；標準 Shift＋; 打「：」，↓ 第二項是「；」。
func TestSemicolonKeyUnchanged(t *testing.T) {
	for _, l := range []layout.Layout{layout.Hsu, layout.Pinyin, layout.Xiaohe} {
		s := newSession()
		s.SetLayout(l)
		if snap := key(s, ";"); snap.Text() != "；" || snap.Candidates != nil {
			t.Fatalf("%s ; 直接打「；」：%q %+v", l.Name(), snap.Text(), snap.Candidates)
		}
	}
	s := newSession()
	if snap := key(s, ":"); snap.Text() != "：" || snap.Candidates != nil {
		t.Fatalf("標準 Shift＋; 打「：」：%q %+v", snap.Text(), snap.Candidates)
	}
	key(s, proto.KeyDown)
	if snap := key(s, "2"); snap.Text() != "；" {
		t.Fatalf("↓ 第二項是「；」：%q", snap.Text())
	}
}
