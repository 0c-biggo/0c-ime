package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// 符號選單按鍵：預設 both，三值都存得回去，不認得的值退回預設並保留原文。
func TestSymbolMenuKeySetting(t *testing.T) {
	if Default().SymbolMenuKey != SymbolMenuBoth {
		t.Fatalf("預設應為 both：%q", Default().SymbolMenuKey)
	}
	for _, value := range []string{SymbolMenuShiftApostrophe, SymbolMenuBacktick, SymbolMenuBoth} {
		s := Default()
		if err := s.Set("symbol-menu-key", value); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `"symbol_menu_key":"`+value+`"`) {
			t.Fatalf("存檔應有 symbol_menu_key=%s：%s", value, data)
		}
		var back Settings
		if err := json.Unmarshal(data, &back); err != nil {
			t.Fatal(err)
		}
		if back.SymbolMenuKey != value {
			t.Fatalf("讀回 %q，應為 %q", back.SymbolMenuKey, value)
		}
	}
	// 缺欄位是預設；不認得的值退回預設，原文保留到下次存檔。
	var s Settings
	if err := json.Unmarshal([]byte(`{}`), &s); err != nil || s.SymbolMenuKey != SymbolMenuBoth {
		t.Fatalf("缺欄位預設 both：%q %v", s.SymbolMenuKey, err)
	}
	if err := json.Unmarshal([]byte(`{"symbol_menu_key":"f9"}`), &s); err != nil || s.SymbolMenuKey != SymbolMenuBoth {
		t.Fatalf("不認得的值退回 both：%q %v", s.SymbolMenuKey, err)
	}
	data, err := json.Marshal(s)
	if err != nil || !strings.Contains(string(data), `"symbol_menu_key":"f9"`) {
		t.Fatalf("不認得的值原文保留：%s %v", data, err)
	}
	// 設定清單裡有這一項，值與標籤齊全。
	found := false
	for _, it := range Default().Items() {
		if it.Key == "symbol-menu-key" {
			found = true
			if it.Default != SymbolMenuBoth || len(it.Values) != 3 || len(it.ValueLabels) != 3 || len(it.ValueHints) != 3 {
				t.Fatalf("項目不完整：%+v", it)
			}
		}
	}
	if !found {
		t.Fatal("設定清單缺 symbol-menu-key")
	}
}

// symbols.txt 與設定檔同層：Linux 標準目錄在 0c，macOS 與 Windows 由宿主給的資料目錄決定。
func TestSymbolsPath(t *testing.T) {
	if runtime.GOOS == "linux" {
		user := filepath.Join(string(filepath.Separator), "home", "u", ".local", "share", "zuin", "user.json")
		want := filepath.Join(string(filepath.Separator), "home", "u", ".local", "share", "0c", "symbols.txt")
		if got := SymbolsPath(user); got != want {
			t.Fatalf("Linux 路徑 %q，應為 %q", got, want)
		}
	}
	// 自訂目錄：與個人檔同層。
	user := filepath.Join(t.TempDir(), "user.json")
	if got, want := SymbolsPath(user), filepath.Join(filepath.Dir(user), "symbols.txt"); got != want {
		t.Fatalf("自訂目錄路徑 %q，應為 %q", got, want)
	}
}

// SymbolsFile：缺檔 present=false；改檔 stamp 跟著變，內容沒變 stamp 不變。
func TestSymbolsFileLoader(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "user.json")
	if _, _, present := SymbolsFile(user); present {
		t.Fatal("缺檔應 present=false")
	}
	path := filepath.Join(dir, "symbols.txt")
	if err := os.WriteFile(path, []byte("常用: ；\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, stamp, present := SymbolsFile(user)
	if !present || string(data) != "常用: ；\n" {
		t.Fatalf("讀檔：%q %v", data, present)
	}
	if _, stamp2, _ := SymbolsFile(user); stamp2 != stamp {
		t.Fatal("內容沒變 stamp 不應變")
	}
	if err := os.WriteFile(path, []byte("常用: ←\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, stamp3, _ := SymbolsFile(user); stamp3 == stamp {
		t.Fatal("改檔後 stamp 應變")
	}
}
