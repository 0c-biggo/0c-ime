//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/product"
)

// 固定回覆錄自靈犀注音。兩套輸入法刻意不同的地方集中在這裡換算，其餘欄位仍逐一比對。

func zhuyinOnly(t *testing.T, why string) {
	t.Helper()
	if product.Zigen {
		t.Skip("靈犀字根沒有這項功能：" + why)
	}
}

// 靈犀字根沒有這些設定，也不回報。
var zhuyinInfo = []string{"caps_lock_off_on_zhuyin", "halfwidth_backslash", "halfwidth_underscore", "halfwidth_double_quote"}

// zigenInfo 把靈犀注音的狀態換成靈犀字根應回報的內容。字根版專屬的設定由各自的測試核對數值，
// 這裡只要求 dayi_address 存在，其他多出的欄位不算不符，新增設定時不必改這份清單。
func zigenInfo(t *testing.T, want, got map[string]any) {
	t.Helper()
	for _, key := range zhuyinInfo {
		delete(want, key)
		if v, ok := got[key]; ok {
			t.Fatalf("靈犀字根不應回報 %s：%v", key, v)
		}
	}
	// open 和 health 共用這組欄位，transfer 等其他回覆的 info 沒有。
	if _, ok := want["all_symbols_halfwidth"]; !ok {
		return
	}
	if got["dayi_address"] != "false" {
		t.Fatalf("dayi_address = %v", got["dayi_address"])
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			t.Logf("字根版專屬欄位 %s = %v", key, got[key])
			delete(got, key)
		}
	}
}

// zigenVocab 換算詞庫狀態：靈犀字根的詞彙頁只管理片語，count 是能當詞用的片語數，上限是片語的上限。
// 數量從磁碟上的 vocab.json 重新計算，不採用引擎回報的值。
func zigenVocab(t *testing.T, want map[string]any, path string) {
	t.Helper()
	if _, ok := want["count"]; !ok || want["limit"] != json.Number(strconv.Itoa(vocab.MaxWords)) {
		return
	}
	want["count"] = json.Number(strconv.Itoa(zigenWords(t, path)))
	want["limit"] = json.Number(strconv.Itoa(vocab.MaxPhrases))
}

func zigenWords(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Phrases []struct{ Text string } }
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, p := range f.Phrases[:min(len(f.Phrases), vocab.MaxPhrases)] {
		if n := utf8.RuneCountInString(p.Text); n >= 2 && n <= vocab.MaxWordRunes && allHan(p.Text) {
			count++
		}
	}
	return count
}

func allHan(s string) bool {
	for _, r := range s {
		if !unicode.Is(unicode.Han, r) {
			return false
		}
	}
	return true
}

// vocabCount 是加入 words 個自訂詞後應回報的 count。靈犀字根只計片語，自訂詞不計入。
func vocabCount(words int) int {
	if product.Zigen {
		return 0
	}
	return words
}

func vocabLimit() int {
	if product.Zigen {
		return vocab.MaxPhrases
	}
	return vocab.MaxWords
}
