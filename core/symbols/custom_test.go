package symbols

import (
	"slices"
	"strings"
	"testing"
)

// symbols.txt 解析：與 C 核心（core/native/palette.c）同一組案例，兩邊行為要一致。
func TestParseCustomSymbols(t *testing.T) {
	tabs, ok := Parse([]byte("# 我的符號\n\n常用: ； ← → ↑ ↓\n慣用： 電話　0912-345-678 地址　台北市\n箭頭: ⇐ ⇒\n"))
	if !ok || len(tabs) != 3 {
		t.Fatalf("解析：%v %+v", ok, tabs)
	}
	if tabs[0].Name != "常用" || !slices.Equal(tabs[0].Items, []string{"；", "←", "→", "↑", "↓"}) {
		t.Fatalf("第一頁照檔案順序：%+v", tabs[0])
	}
	// 全形空白是文字的一部分，不切分；慣用詞句整串是一個項目。
	if !slices.Equal(tabs[1].Items, []string{"電話　0912-345-678", "地址　台北市"}) {
		t.Fatalf("全形空白不切分：%q", tabs[1].Items)
	}
	if tabs[2].Name != "箭頭" {
		t.Fatalf("全形冒號也算分類分隔：%+v", tabs[2])
	}
	// 半形空格就是分隔：同一串用半形空格寫會切成兩個項目。
	tabs, ok = Parse([]byte("慣用: 電話 0912\n"))
	if !ok || !slices.Equal(tabs[0].Items, []string{"電話", "0912"}) {
		t.Fatalf("半形空格切分：%v %+v", ok, tabs)
	}
	// 連續半形空格與行尾半形空格不產生空項目；CRLF 與 BOM 照常。
	tabs, ok = Parse([]byte("\ufeff常用:  ；   ← \r\n"))
	if !ok || !slices.Equal(tabs[0].Items, []string{"；", "←"}) {
		t.Fatalf("BOM/CRLF/連續空格：%v %+v", ok, tabs)
	}
	// # 只在行首是註解，項目裡的 # 照常。
	tabs, ok = Parse([]byte("常用: # ★\n"))
	if !ok || !slices.Equal(tabs[0].Items, []string{"#", "★"}) {
		t.Fatalf("項目裡的 #：%v %+v", ok, tabs)
	}
}

func TestParseCustomSymbolsRejectsBadFiles(t *testing.T) {
	for name, data := range map[string]string{
		"空檔案":      "",
		"只有註解":     "# 什麼都沒有\n\n",
		"沒有冒號":     "常用 ； ←\n",
		"沒有項目":     "常用:\n",
		"分類名空白":    ": ；\n",
		"最近是保留名":   "最近: ；\n",
		"分類重複":     "常用: ；\n常用: ←\n",
		"含 Tab":    "常用:\t；\n",
		"控制字元":     "常用: ；\x01\n",
		"不是 UTF-8": "常用: \xff\n",
		"項目太長":     "慣用: " + strings.Repeat("字", maxCustomRunes+1) + "\n",
		"分類名太長":    strings.Repeat("字", maxCustomName+1) + ": ；\n",
	} {
		if tabs, ok := Parse([]byte(data)); ok {
			t.Errorf("%s 應退回內建目錄，得到 %+v", name, tabs)
		}
	}
	// 上限邊界內照常。
	if _, ok := Parse([]byte("慣用: " + strings.Repeat("字", maxCustomRunes) + "\n")); !ok {
		t.Error("項目剛好上限應可用")
	}
}

// 預設「常用」頁：原始定義的「；」打頭，後面是方向鍵符號，項目都在目錄裡（ID 穩定）。
func TestCommonTab(t *testing.T) {
	want := []string{"；", "←", "→", "↑", "↓", "↖", "↗", "↘", "↙"}
	if Common.Name != "常用" || !slices.Equal(Common.Items, want) {
		t.Fatalf("常用頁：%+v", Common)
	}
	for _, item := range Common.Items {
		if !Contains(item) {
			t.Errorf("%q 不在目錄裡", item)
		}
	}
}
