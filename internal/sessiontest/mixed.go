package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// EnglishBoundary 照真實資料包的量級收字：ㄋㄧˇ（你）與 ㄧˇ（以）單字機率相當，
// ㄋㄧㄡˇ（紐）、ㄋㄧㄠˋ（尿）、ㄙㄚ˙（挱）遠低於 ㄧㄡˇ（有）、ㄧㄠˋ（要）。英文字典有 hello／hellos 這類
// 「英文字＋s」也是單字的組合；ok、gmail、iphone 不在字典裡。
func EnglishBoundary() (*lexicon.Mem, *lm.Mem, []english.Word) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", 1e-3}, {"以", "ㄧˇ", 1e-3}, {"好", "ㄏㄠˇ", 2.4e-4}, {"你好", "ㄋㄧˇ ㄏㄠˇ", 1e-4},
		{"我", "ㄨㄛˇ", 2e-3}, {"有", "ㄧㄡˇ", 1.5e-3}, {"紐", "ㄋㄧㄡˇ", 4e-6}, {"要", "ㄧㄠˋ", 9e-4}, {"尿", "ㄋㄧㄠˋ", 4e-6},
		{"的", "ㄉㄜ˙", 1.6e-2}, {"挱", "ㄙㄚ˙", 3e-8}, {"狗", "ㄍㄡˇ", 3.5e-5}, {"斥", "ㄔˋ", 2e-5}, {"是", "ㄕˋ", 5e-3},
		{"欸", "ㄟˋ", 1e-4}, {"與", "ㄩˇ", 5e-4}, {"艮", "ㄍㄣˇ", 1e-6}, {"社", "ㄕㄜˋ", 2e-4},
		{"會", "ㄏㄨㄟˋ", 1.1e-3}, {"為", "ㄨㄟˋ", 1.2e-3}, {"柳", "ㄌㄧㄡˇ", 2e-5},
		{"嗎", "ㄇㄚ˙", 3e-4}, {"滿", "ㄇㄢˇ", 2e-4}, {"們", "ㄇㄣ˙", 5e-5},
		{"應", "ㄧㄥˋ", 1.7e-4}, {"競", "ㄐㄧㄥˋ", 1.2e-4}, {"呃", "ㄜ˙", 2e-6},
		{"爾", "ㄦˇ", 1e-4}, {"二", "ㄦˋ", 3e-4}, {"偶", "ㄡˇ", 5e-5}, {"天", "ㄊㄧㄢ", 1e-3}, {"換", "ㄏㄨㄢˋ", 2e-4},
		{"一", "ㄧ", 2e-3}, {"誒", "ㄟ", 1e-5}, {"資", "ㄗ", 3e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	var words []english.Word
	for _, w := range []string{"hello", "hellos", "test", "tests", "app", "apps", "line", "zoom", "world", "step", "page", "user", "name", "win", "kevin", "is", "hell", "zoo", "st", "use", "api"} {
		words = append(words, english.Word{Text: w, Weight: 65})
	}
	return lex, sys, words
}

// TokenBoundary 照真實資料包的量級收字；ok、gcp、ai、gg、nina 不在英文字典裡，air、ok 的 okay 在。
func TokenBoundary() (*lexicon.Mem, *lm.Mem, []english.Word) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"嗎", "ㄇㄚ˙", 2e-3}, {"吧", "ㄅㄚ˙", 2e-3}, {"啦", "ㄌㄚ˙", 2e-3}, {"的", "ㄉㄜ˙", 1.6e-2}, {"了", "ㄌㄜ˙", 5e-3},
		{"是", "ㄕˋ", 5e-3}, {"在", "ㄗㄞˋ", 3e-3}, {"大", "ㄉㄚˋ", 3e-3}, {"但", "ㄉㄢˋ", 1e-3}, {"半", "ㄅㄢˋ", 4e-4}, {"版", "ㄅㄢˇ", 2e-4},
		{"拔", "ㄅㄚˊ", 3e-5}, {"膽", "ㄉㄢˇ", 2e-5}, {"白", "ㄅㄞˊ", 3e-4}, {"我", "ㄨㄛˇ", 2e-3}, {"天", "ㄊㄧㄢ", 1e-3}, {"今", "ㄐㄧㄣ", 5e-4},
		{"法", "ㄈㄚˇ", 4e-4}, {"泡", "ㄆㄠˋ", 4e-5}, {"晶", "ㄐㄧㄥ", 2e-5}, {"競", "ㄐㄧㄥˋ", 1.2e-4}, {"應", "ㄧㄥˋ", 1.7e-4}, {"財", "ㄘㄞˊ", 2e-4},
		{"盤", "ㄆㄢˊ", 1e-4}, {"貓", "ㄇㄠ", 5e-5}, {"罵", "ㄇㄚˋ", 5e-5}, {"馬", "ㄇㄚˇ", 2e-4}, {"滿", "ㄇㄢˇ", 2e-4}, {"案", "ㄢˋ", 3e-4},
		{"啊", "ㄚ˙", 8e-4}, {"二", "ㄦˋ", 3e-4}, {"爾", "ㄦˇ", 1e-4}, {"挱", "ㄙㄚ˙", 3e-8}, {"跌", "ㄉㄧㄝˊ", 3e-4}, {"都", "ㄉㄡ", 1e-3},
		{"美", "ㄇㄟˇ", 8e-4}, {"收", "ㄕㄡ", 3e-4}, {"崩", "ㄅㄥ", 3e-5},
		{"安", "ㄢ", 3e-4}, {"裝", "ㄓㄨㄤ", 3e-4}, {"站", "ㄓㄢˋ", 3e-4}, {"俺", "ㄢˇ", 1e-4}, {"把", "ㄅㄚˇ", 1e-3}, {"答", "ㄉㄚˊ", 2e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	var words []english.Word
	for _, w := range []string{"hello", "air", "okay", "http", "the", "model", "paypal", "jolts", "mac"} {
		words = append(words, english.Word{Text: w, Weight: 65})
	}
	return lex, sys, words
}

// KnownAlnum 收 #249 後續三項要用的字，量級照 0.2.10 資料包：嘚 是 ㄉㄜ 唯一的字而且罕用。
func KnownAlnum() (*lexicon.Mem, *lm.Mem, []english.Word) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"班", "ㄅㄢ", 5e-4}, {"阿", "ㄚ", 3e-4}, {"埃", "ㄞ", 2e-5}, {"之", "ㄓ", 1e-3}, {"一", "ㄧ", 2e-3}, {"安", "ㄢ", 3e-4},
		{"嘚", "ㄉㄜ", 1e-7}, {"的", "ㄉㄜ˙", 1.6e-2}, {"呃", "ㄜ˙", 2e-5}, {"我", "ㄨㄛˇ", 2e-3},
		{"都", "ㄉㄡ", 2e-3}, {"至", "ㄓˋ", 5e-4}, {"少", "ㄕㄠˇ", 5e-4}, {"直", "ㄓˊ", 5e-4},
		{"站", "ㄓㄢˋ", 3e-4}, {"案", "ㄢˋ", 3e-4}, {"吧", "ㄅㄚ˙", 1e-3}, {"啊", "ㄚ˙", 1e-3}, {"辦", "ㄅㄢˋ", 3e-4},
		{"日", "ㄖˋ", 5e-4}, {"電", "ㄉㄧㄢˋ", 5e-4}, {"晏", "ㄧㄢˋ", 1e-5},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	var words []english.Word
	for _, w := range []string{"a", "i", "win", "windows", "java", "gen", "line", "bug", "mini", "raid", "us", "top"} {
		words = append(words, english.Word{Text: w, Weight: 65})
	}
	return lex, sys, words
}

// EnglishVocab：標準排列 ls 是 ㄋㄠ（孬）、rm 是 ㄐㄩ（居），一聲都有字，混打原本顯示成注音（#146）。
// 英文字典收 lsd、rmb 這類以 ls、rm 開頭的字，走 firstTone 的路徑（英文前綴也照樣顯示一聲注音）。
func EnglishVocab() (*lexicon.Mem, *lm.Mem, []english.Word) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"孬", "ㄋㄠ", 1e-5}, {"腦", "ㄋㄠˇ", 2e-4}, {"居", "ㄐㄩ", 1e-4}, {"句", "ㄐㄩˋ", 1e-4},
		{"我", "ㄨㄛˇ", 1e-2}, {"是", "ㄕˋ", 5e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	var dict []english.Word
	for _, w := range []string{"lsd", "rmb", "hello", "git"} {
		dict = append(dict, english.Word{Text: w, Weight: 65})
	}
	return lex, sys, dict
}
