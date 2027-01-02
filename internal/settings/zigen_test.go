//go:build zigen

package settings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 靈犀字根的設定：拿掉只對注音有作用的項目，其他項目的鍵與預設值不變，畫面上的文字不提注音。
func TestZigenItems(t *testing.T) {
	removed := []string{"selection", "punctuation", "mixed-input", "auto-candidates", "right-accepts-rewrite", "toneless",
		"keyboard-layout", "style-shift-delete", "caps-lock-off-on-zhuyin",
		"halfwidth-backslash", "halfwidth-underscore", "halfwidth-double-quote", "fuzzy-z-zh", "fuzzy-c-ch", "fuzzy-s-sh", "fuzzy-en-eng"}
	s := Default()
	for _, key := range removed {
		var se *SetError
		if err := s.Set(key, "on"); !errors.As(err, &se) || se.Code != "unknown_key" {
			t.Errorf("set %s：%v", key, err)
		}
		if _, ok := Keys()[key]; ok {
			t.Errorf("Keys 還有 %s", key)
		}
	}
	for goos, want := range map[string]int{"linux": 37, "windows": 38, "darwin": 38} {
		items := s.itemsOn(goos)
		if len(items) != want {
			t.Errorf("%s 有 %d 項，應為 %d", goos, len(items), want)
		}
		for _, it := range items {
			texts := []string{it.Label, it.Description, strings.Join(it.Keywords, " ")}
			for _, m := range []map[string]string{it.ValueLabels, it.ValueHints} {
				for _, text := range m {
					texts = append(texts, text)
				}
			}
			if text := strings.Join(texts, "\n"); strings.Contains(text, "注音") || strings.Contains(text, "聲調") {
				t.Errorf("%s %s：%s", goos, it.Key, text)
			}
			if it.Locked || it.HelpURL != "" {
				t.Errorf("%s %s 被鎖住或有說明連結：%+v", goos, it.Key, it)
			}
		}
	}
}

// 說明要合字根版實際的行為（core/native/zigen.c、cangjie.c）：選字鍵與每頁候選數在匯入的碼表另有規則，
// 只對速成有作用的選項寫明。長度同 TestDescriptionsStayShort。
func TestZigenTextsMatchTheEngine(t *testing.T) {
	items := map[string]Item{}
	for _, goos := range helpGOOS {
		for _, it := range Default().itemsOn(goos) {
			items[it.Key] = it
			checkOneSentence(t, goos+" "+it.Key+" 的說明", it.Description)
			for value, hint := range it.ValueHints {
				checkOneSentence(t, goos+" "+it.Key+"="+value+" 的提示", hint)
			}
		}
	}
	for text, want := range map[string]string{
		items["chinese-completion"].Description:         "有提示時按 Tab 補全，速成留在組字區，其他輸入法直接送出。",
		items["style-tab"].ValueLabels["0c"]:            "接受補全",
		items["style-tab"].ValueHints["0c"]:             "補上提示的字詞，選擇其他操作時改按 → 補全。",
		items["document-context"].Description:           "選字、猜字和補全時，參考你剛送出的文字。",
		items["selection-keys"].Description:             "行列、大易、靈米和自訂碼表用自己的選字鍵，不受影響。",
		items["style-page-size"].Description:            "每頁顯示幾個字詞；行列、大易固定十個，自訂碼表不超過選字鍵數。",
		items["style-shift-space"].ValueHints["single"]: "開候選窗，只列單一個字；只有速成有作用。",
		items["selection-keys"].ValueHints[SelectHome]:  "打碼時字母是字根，要按數字鍵選；速成按 ↓ 之後才能按字母選。",
		items["style-candidate-navigation"].Description: "速成選字和英文補字時方向鍵怎麼移動，其他輸入法一律依候選排列。",
	} {
		if text != want {
			t.Errorf("%q，應為 %q", text, want)
		}
	}
}

// 符號鍵的例外要寫出來（cangjie.c）：碼表的字根鍵不受標點寬度影響；大易的 = 與 ` 另有用途；「所有符號鍵打半形」時，
// 大易那六個鍵不打全形標點，選地址的照打地址。
func TestZigenSymbolTextsNameTheExceptions(t *testing.T) {
	read := func(width string) map[string]Item {
		s := Default()
		if err := s.Set("shift-symbol-halfwidth", width); err != nil {
			t.Fatal(err)
		}
		items := map[string]Item{}
		for _, it := range s.Items() {
			items[it.Key] = it
		}
		return items
	}
	items, all := read("on"), read("all")
	for text, want := range map[string]string{
		items["emoji-shortcut"].Description:                "大易按 = 再按 Tab",
		items["emoji-equals-first"].Description:            "選單開著時再按 =",
		items["style-candidate-space"].Description:         "大易一律選字",
		items["dayi-keys"].Description:                     "符號選單按 = 再按 Shift＋Tab",
		items["style-punctuation"].ValueHints["microsoft"]: "大易除外",
		items["style-punctuation"].ValueHints["cangjie"]:   "其他同靈犀",
		items["shift-symbol-halfwidth"].ValueHints["all"]:  "字根以外的符號鍵",
		items["dayi-keys"].ValueHints["punctuation"]:       "打逗號",
		all["dayi-keys"].ValueHints["punctuation"]:         "現在打鍵盤上印的符號",
	} {
		checkOneSentence(t, want, text)
		if !strings.Contains(text, want) {
			t.Errorf("%q 沒有 %q", text, want)
		}
	}
	if address := items["dayi-keys"].ValueHints["address"]; address == "" || address != all["dayi-keys"].ValueHints["address"] {
		t.Errorf("地址的提示 %q、%q", address, all["dayi-keys"].ValueHints["address"])
	}
}

// 新安裝及已存的 0c 都沿用靈犀標點；只有主動改成 cangjie 才切換。
func TestZigenCangjiePunctuation(t *testing.T) {
	s, path := Default(), filepath.Join(t.TempDir(), FileName)
	punctuation := func(s Settings) Item {
		items := s.Items()
		return items[slices.IndexFunc(items, func(it Item) bool { return it.Key == "style-punctuation" })]
	}
	it := punctuation(s)
	if it.Value != "0c" || !slices.Equal(it.Values, []string{"0c", "cangjie", "microsoft", "standard", "chewing"}) ||
		it.ValueLabels["0c"] != "靈犀" || it.ValueLabels["cangjie"] != "倉頡參考" {
		t.Fatalf("%+v", it)
	}
	for _, value := range []string{"0c", "cangjie", "0c"} {
		if err := s.Set("style-punctuation", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.ReadOnly() || punctuation(back).Value != value || back.ProfileRules().Punctuation != value {
			t.Fatalf("讀回 %v，唯讀 %v，%+v", err, back.ReadOnly(), punctuation(back))
		}
		s = back
	}
}

// 沒有輸入習慣，每一項都能直接改、存檔後讀回來。
func TestZigenEveryItemCanBeSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s := Default()
	want := map[string]string{}
	for _, it := range s.Items() {
		value := it.Values[len(it.Values)-1]
		if value == it.Value {
			value = it.Values[0]
		}
		if err := s.Set(it.Key, value); err != nil {
			t.Fatalf("%s=%s：%v", it.Key, value, err)
		}
		want[it.Key] = value
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range loaded.Items() {
		if it.Value != want[it.Key] {
			t.Errorf("%s 讀回 %s，存的是 %s", it.Key, it.Value, want[it.Key])
		}
	}
}

// 連按兩次 Backspace：預設關閉，只收選單裡的間隔。舊檔的怪值原樣留著。
func TestZigenDoubleBackspace(t *testing.T) {
	if v, _ := Default().Value("double-backspace"); v != "off" {
		t.Fatalf("預設 %q", v)
	}
	for _, goos := range helpGOOS {
		for _, it := range Default().itemsOn(goos) {
			if it.Key == "double-backspace" && strings.Contains(it.Description, "多按會刪到前面的字") != (goos == "windows") {
				t.Errorf("%s 的說明 %q", goos, it.Description)
			}
		}
	}
	path := filepath.Join(t.TempDir(), FileName)
	for value, ms := range map[string]int{"100": 100, "130": 130, "150": 150, "170": 170, "200": 200, "off": 0} {
		s := Default()
		if err := s.Set("double-backspace", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if v, _ := back.Value("double-backspace"); err != nil || v != value || back.DoubleBackspaceMS != ms {
			t.Errorf("存 %s 讀回 %s（%d 毫秒）%v", value, v, back.DoubleBackspaceMS, err)
		}
	}
	for _, bad := range []string{"250", "300", `"200"`, "-1", "null", "true"} {
		if err := os.WriteFile(path, []byte(`{"schema":2,"double_backspace_ms":`+bad+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.DoubleBackspaceMS != 0 {
			t.Fatalf("%s：%d %v", bad, s.DoubleBackspaceMS, err)
		}
		if bad == "null" {
			continue // JSON 的 null 等於沒有設定
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"double_backspace_ms": `+bad) {
			t.Errorf("沒有保留 %s：%s", bad, b)
		}
	}
	s := Default()
	var se *SetError
	if err := s.Set("double-backspace", "250"); !errors.As(err, &se) || se.Code != CodeInvalidValue {
		t.Errorf("250：%v", err)
	}
}

// 「打錯字根時自動送出猜測的字」預設關，讀不懂的值當關閉，存檔時保留原文。
func TestZigenGuessAutoCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	for _, c := range []struct{ raw, want string }{{"true", "on"}, {"false", "off"}, {`"on"`, "off"}, {"1", "off"}} {
		if err := os.WriteFile(path, []byte(`{"schema":1,"guess_auto_commit":`+c.raw+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if got, _ := s.Value("guess-auto-commit"); err != nil || got != c.want {
			t.Fatalf("%s 讀成 %q %v", c.raw, got, err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"guess_auto_commit": `+c.raw) {
			t.Errorf("存檔後沒有保留 %s：%s", c.raw, b)
		}
	}
	s := Default()
	if got, _ := s.Value("guess-auto-commit"); got != "off" {
		t.Errorf("預設 %q", got)
	}
	var se *SetError
	if err := s.Set("guess-auto-commit", "yes"); !errors.As(err, &se) || se.Code != CodeInvalidValue {
		t.Errorf("yes：%v", err)
	}
	// 從讀不懂的值開始改，原文不留下。
	for _, value := range []string{"on", "off"} {
		if err := os.WriteFile(path, []byte(`{"schema":2,"guess_auto_commit":1}`), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set("guess-auto-commit", value); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if got, _ := back.Value("guess-auto-commit"); err != nil || got != value {
			t.Errorf("存 %s 讀回 %q %v", value, got, err)
		}
		if b, _ := os.ReadFile(path); strings.Contains(string(b), `"guess_auto_commit": 1`) {
			t.Errorf("改成 %s 後還留著原文：%s", value, b)
		}
	}
}
