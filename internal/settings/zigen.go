package settings

import (
	"slices"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// zhuyinOnly 是只對注音有作用的項目，靈犀字根（product.Zigen）不提供：速成、倉頡在引擎裡固定不用它們
// （core/native/zigen.c 的 zc_root_options），字根版也沒有模型與個人學習。設定檔的欄位照舊讀寫，兩套格式相同。
var zhuyinOnly = []string{
	"selection", "punctuation", "mixed-input", "chinese-completion", "right-accepts-rewrite", "toneless",
	"personal-learning", "keyboard-layout", "style-shift-delete",
	"fuzzy-z-zh", "fuzzy-c-ch", "fuzzy-s-sh", "fuzzy-en-eng",
	"left-shift", PreviewRetiredKey, // 靈犀注音舊版的鍵
}

// offered 回報這個產品有沒有某一項設定。
func offered(key string) bool { return !product.Zigen || !slices.Contains(zhuyinOnly, key) }

// offeredSpecs 是介面與命令列看得到的項目。
func offeredSpecs(goos string) []spec {
	list := specsOn(goos)
	if !product.Zigen {
		return list
	}
	list = slices.DeleteFunc(list, func(sp spec) bool { return !offered(sp.key) })
	for i := range list {
		if text := zigenDescription(goos, list[i].key); text != "" {
			list[i].description = text
		}
		if list[i].key == "zhuyin-error-hint" {
			list[i].label = "打錯字根時提示"
		}
	}
	return list
}

// zigenDescription 是字根版另外寫的說明；沒有的沿用原文。行為見 core/native/zigen.c、cangjie.c：
// 速成滿兩碼就換成字留在組字區，倉頡一次送出一個字，沒有「組字中」可以改。
func zigenDescription(goos, key string) string {
	switch key {
	case "document-context":
		return "速成會參考你剛送出的文字來選字。"
	case "esc-clear":
		return "關閉時 Esc 只清除還沒打完的碼，已組好的字保留。"
	case "space-selects":
		return "關閉後，速成的候選只有一頁時，按空白會輸入空格，選字改按 ↓。"
	case "style-candidate-space":
		return "速成按 ↓ 選字時，按空白鍵做什麼。"
	case "zhuyin-error-hint":
		if goos == "linux" {
			return "碼沒有對應的字時，把組字區的字根標示出來。"
		}
		return "碼沒有對應的字時，發出提示音。"
	}
	return ""
}

// itemHelp 是 Item.HelpURL：官網的設定說明目前只寫靈犀注音，字根版不給連結。
func itemHelp(key string) string {
	if product.Zigen {
		return ""
	}
	return HelpURL(key)
}
