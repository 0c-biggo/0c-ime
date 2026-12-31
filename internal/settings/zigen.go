package settings

import (
	"slices"

	"github.com/0c-biggo/0c-ime/internal/product"
)

// zhuyinOnly 是只對注音有作用的項目，靈犀字根（product.Zigen）不提供：速成、倉頡在引擎裡固定不用它們
// （core/native/zigen.c 的 zc_root_options），字根版也沒有神經模型。設定檔的欄位照舊讀寫，兩套格式相同。
var zhuyinOnly = []string{
	"selection", "punctuation", "mixed-input", "auto-candidates", "right-accepts-rewrite", "toneless",
	"keyboard-layout", "style-shift-delete", "caps-lock-off-on-zhuyin",
	"halfwidth-backslash", "halfwidth-underscore", "halfwidth-double-quote",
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
		if list[i].key == "personal-learning" {
			list[i].label = "記住常用詞"
		}
		if list[i].key == "zhuyin-error-hint" {
			list[i].label = "打錯字根時提示"
		}
	}
	return list
}

// zigenDescription 是字根版另外寫的說明；沒有的沿用原文。行為見 core/native/zigen.c、cangjie.c：速成滿兩碼就換成字留在
// 組字區，可以回頭修改；其他的一次送出一個字，沒有「組字中」可以改。只對速成有作用的項目，設定程式放在
// 「只有速成」一組（platforms/settings/ui/app.js 的 inputPages），對其他輸入法只有部分作用的寫在這裡。
func zigenDescription(goos, key string) string {
	switch key {
	case "personal-learning":
		return "讓常用詞優先補全，關閉後暫停記錄和使用習慣，自訂詞仍可用。"
	case "chinese-completion":
		return "有提示時按 Tab 補全，速成留在組字區，其他輸入法直接送出。"
	case "document-context":
		return "選字、猜字和補全時，參考你剛送出的文字。"
	case "esc-clear":
		return "關閉時 Esc 只清除還沒打完的碼，已組好的字保留。"
	case "space-selects":
		return "關閉後，候選只有一頁時按空白會輸入空格，選字改按 ↓。"
	case "selection-keys":
		return "行列、大易、靈米和自訂碼表用自己的選字鍵，不受影響。"
	case "style-page-size":
		return "每頁顯示幾個字詞；行列、大易固定十個，自訂碼表不超過選字鍵數。"
	case "style-candidate-space":
		return "速成按 ↓ 選字，或選 Emoji、符號時，按空白鍵做什麼；大易一律選字。"
	case "style-candidate-navigation":
		return "速成選字和英文補字時方向鍵怎麼移動，其他輸入法一律依候選排列。"
	case "emoji-shortcut":
		return "中文模式按 = 開 Emoji 選單，大易按 = 再按 Tab；選單裡按 Tab 切換顏文字。"
	case "emoji-equals-first": // 大易的 == 是符號碼，選單開著時才打得出等號
		return "關閉時第一項直接是表情；選單開著時再按 = 也能打出等號。"
	case "cjk-latin-space":
		return "在中文與英文、數字之間補半形空格，只看同一次送出的字，所以主要用在速成。"
	case "zhuyin-error-hint":
		if goos == "linux" {
			return "碼沒有對應的字時，把組字區的字根標示出來。"
		}
		return "碼沒有對應的字時，發出提示音。"
	}
	return ""
}

// zigenValues 換掉字根版裡不合實際的選項名稱與提示；沒有的沿用原文。
func (s Settings) zigenValues(it *Item) {
	switch it.Key {
	case "style-tab":
		it.ValueLabels["0c"] = "接受補全"
		it.ValueHints["0c"] = "補上提示的字詞，選擇其他操作時改按 → 補全。"
	case "dayi-keys":
		if s.AllSymbolsHalfwidth {
			it.ValueHints["punctuation"] = "「標點寬度」選了「所有符號鍵打半形」，現在打鍵盤上印的符號。"
		}
	case "style-shift-space":
		it.ValueHints["single"] = "開候選窗，只列單一個字；只有速成有作用。"
	case "style-shift-letter":
		it.ValueHints["inline"] = "打出大寫字母；速成還在組字時，會留在組字裡。"
	case "selection-keys":
		for value := range it.ValueHints {
			it.ValueHints[value] = "打碼時字母是字根，要按數字鍵選；速成按 ↓ 之後才能按字母選。"
		}
	}
}

// itemHelp 是 Item.HelpURL：官網的設定說明目前只寫靈犀注音，字根版不給連結。
func itemHelp(key string) string {
	if product.Zigen {
		return ""
	}
	return HelpURL(key)
}
