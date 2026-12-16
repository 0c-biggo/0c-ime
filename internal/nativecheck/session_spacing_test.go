//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
	"testing"
)

func (s *touchProbe) spacing(text string, verbatim []string) string {
	s.Helper()
	arg, err := json.Marshal([]any{text, verbatim})
	if err != nil {
		s.Fatal(err)
	}
	var out string
	if err := json.Unmarshal([]byte(s.query("observe\tspacing\t"+string(arg))), &out); err != nil {
		s.Fatal(err)
	}
	return out
}

// #273（GitHub 0c-ime#58）：設定「中英文之間自動加空格」只在同一次送出的文字裡，漢字與 ASCII 英文字母直接相連時
// 補一個半形空格。全形標點、已有空白、數字、換行旁不補；英文字內部與大小寫不動。
func TestSpaceCJKLatinRules(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t268435456")
	for _, tc := range []struct{ in, want string }{
		// issue 的範例
		{"今天用VS Code寫Python", "今天用 VS Code 寫 Python"},
		{"用ChatGPT整理資料", "用 ChatGPT 整理資料"},
		{"API文件", "API 文件"},
		{"今天用 Python 寫程式", "今天用 Python 寫程式"},
		{"我用Python，接著測試", "我用 Python，接著測試"},
		// 已有空白只補缺的一邊；全形空白也算空白
		{"用 Python寫", "用 Python 寫"},
		{"用　Python　寫", "用　Python　寫"},
		// 全形標點、半形標點旁不補
		{"「Python」", "「Python」"},
		{"（API）文件", "（API）文件"},
		{"用C++寫", "用 C++寫"},
		{"用.NET寫", "用.NET 寫"},
		// 數字先不處理（L1）：英文後面接數字、數字接漢字都不補
		{"用Python3寫", "用 Python3寫"},
		{"3月", "3月"},
		{"第2版", "第2版"},
		// 英文字內部、大小寫照舊；換行旁不補
		{"iPhone手機", "iPhone 手機"},
		{"我\nOK", "我\nOK"},
		{"OK\n我", "OK\n我"},
		// 全形英數、注音符號、假名、Emoji 不是漢字或 ASCII 字母
		{"用Ｐｙｔｈｏｎ寫", "用Ｐｙｔｈｏｎ寫"},
		{"我ㄒA", "我ㄒA"},
		{"テストA", "テストA"},
		{"😀A", "😀A"},
		// 擴充區的漢字也算
		{"𠀋A", "𠀋 A"},
		// 句首、句尾不加
		{"A", "A"}, {"我", "我"}, {"", ""},
		// 簡體字一樣是漢字
		{"用VS Code写Python", "用 VS Code 写 Python"},
	} {
		if got := s.spacing(tc.in, nil); got != tc.want {
			t.Errorf("%q：%q，要 %q", tc.in, got, tc.want)
		}
	}
}

func TestSpaceCommitVerbatimRanges(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t805306368")
	off := openProbe(t, sessiontest.Basic, "s\t0\t0")
	for _, tc := range []struct {
		in       string
		verbatim []string
		want     string
	}{
		{"用ABC寫", []string{"ABC"}, "用 ABC 寫"},
		{"寫第2版和第2版", []string{"第2版"}, "寫第2版和第2版"},
		{"第2版", nil, "第 2 版"},
		{"第2版", []string{""}, "第 2 版"},
		{"第2版", []string{"第3版"}, "第 2 版"},
		{"第2版", []string{"2"}, "第 2 版"},         // 只有一個字元的片語沒有內部
		{"共3個第2版", []string{"第2版"}, "共 3 個第2版"}, // 片語以外的照補
		{"用Python3第2版", []string{"Python3第2版"}, "用 Python3第2版"},
		{"A第2版B", []string{"第2版"}, "A 第2版 B"},
		{"統編12345678號", []string{"統編12345678", "8號"}, "統編12345678號"}, // 兩段重疊：聯集
	} {
		if got := s.spacing(tc.in, tc.verbatim); got != tc.want {
			t.Errorf("%q %q：%q，要 %q", tc.in, tc.verbatim, got, tc.want)
		}
		if got := off.spacing(tc.in, tc.verbatim); got != tc.in {
			t.Errorf("%q 都關：%q", tc.in, got)
		}
	}
}
