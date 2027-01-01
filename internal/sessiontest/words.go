// Package sessiontest 提供 Go 參考輸入框和 C 服務回歸共用的小詞庫。
// 每次建立獨立的詞庫和詞頻表，供個別案例加入詞條或修改機率。
package sessiontest

import (
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func Basic() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"想", "ㄒㄧㄤˇ", 3e-3}, {"吃", "ㄔ", 2e-3},
		{"景", "ㄐㄧㄥˇ", 1e-3}, {"井", "ㄐㄧㄥˇ", 3e-4}, {"風", "ㄈㄥ", 6e-4}, {"風景", "ㄈㄥ ㄐㄧㄥˇ", 2e-4},
		{"嘛", "ㄇㄚˊ", 5e-4}, {"麻煩", "ㄇㄚˊ ㄈㄢˊ", 3e-4}, // ㄈㄢˊ 沒有單字：只能靠「麻煩」到達
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func Toneless() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"你", "ㄋㄧˇ", 1e-2}, {"泥", "ㄋㄧˊ", 2e-4}, {"逆", "ㄋㄧˋ", 1e-4}, {"妮", "ㄋㄧ", 5e-5},
		{"好", "ㄏㄠˇ", 5e-3}, {"號", "ㄏㄠˋ", 1e-3}, {"豪", "ㄏㄠˊ", 2e-4}, {"你好", "ㄋㄧˇ ㄏㄠˇ", 2e-3},
		{"先", "ㄒㄧㄢ", 2e-3}, {"現", "ㄒㄧㄢˋ", 3e-3}, {"西", "ㄒㄧ", 1e-3}, {"安", "ㄢ", 1e-3}, {"西安", "ㄒㄧ ㄢ", 1e-4},
		{"在", "ㄗㄞˋ", 8e-3}, {"現在", "ㄒㄧㄢˋ ㄗㄞˋ", 2e-3},
		{"會", "ㄏㄨㄟˋ", 6e-3}, {"回", "ㄏㄨㄟˊ", 3e-3}, {"議", "ㄧˋ", 5e-4}, {"憶", "ㄧˋ", 2e-4},
		{"會議", "ㄏㄨㄟˋ ㄧˋ", 6e-4}, {"回憶", "ㄏㄨㄟˊ ㄧˋ", 3e-4}, {"會意", "ㄏㄨㄟˋ ㄧˋ", 1e-5},
		{"我", "ㄨㄛˇ", 1e-2}, {"們", "ㄇㄣ˙", 5e-3}, {"門", "ㄇㄣˊ", 1e-3}, {"我們", "ㄨㄛˇ ㄇㄣ˙", 3e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func ETen() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"想", "ㄒㄧㄤˇ", 3e-3}, {"吃", "ㄔ", 2e-3}, {"是", "ㄕˋ", 1e-2},
		{"此", "ㄘˇ", 1e-3}, {"次", "ㄘˋ", 2e-3}, {"二", "ㄦˋ", 2e-3}, {"兒", "ㄦˊ", 1e-3}, {"而", "ㄦˊ", 2e-3},
		{"知", "ㄓ", 1e-3}, {"去", "ㄑㄩˋ", 2e-3}, {"字", "ㄗˋ", 1e-3}, {"的", "ㄉㄜ˙", 3e-2},
		{"風", "ㄈㄥ", 6e-4}, {"景", "ㄐㄧㄥˇ", 1e-3}, {"風景", "ㄈㄥ ㄐㄧㄥˇ", 2e-4},
		{"班", "ㄅㄢ", 5e-4}, {"嗯", "ㄣ", 1e-4}, {"昂", "ㄤˊ", 1e-4}, {"嘛", "ㄇㄚ˙", 5e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

// ETenMixed 是 #170 後續四例的詞庫：標點聲母一聲（吃、資、之、詩、疵）、檔案展示、x264 的無，
// 之後接一、意的前後文案例（之一、之意）。詩與疵的機率刻意壓低，證明入格不看詞頻、只看注音身分。
func ETenMixed() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"吃", "ㄔ", 2e-3}, {"飯", "ㄈㄢˋ", 2e-3}, {"吃飯", "ㄔ ㄈㄢˋ", 1e-3}, {"范", "ㄈㄢˋ", 1e-4},
		{"資", "ㄗ", 3e-4}, {"料", "ㄌㄧㄠˋ", 5e-4}, {"資料", "ㄗ ㄌㄧㄠˋ", 1e-3}, {"廖", "ㄌㄧㄠˋ", 1e-4},
		{"檔", "ㄉㄤˇ", 3e-4}, {"黨", "ㄉㄤˇ", 5e-4}, {"案", "ㄢˋ", 3e-4}, {"檔案", "ㄉㄤˇ ㄢˋ", 8e-4},
		{"展", "ㄓㄢˇ", 3e-4}, {"示", "ㄕˋ", 5e-4}, {"展示", "ㄓㄢˇ ㄕˋ", 8e-4},
		{"無", "ㄨˊ", 1e-3}, {"之", "ㄓ", 1e-3}, {"詩", "ㄕ", 2e-5}, {"疵", "ㄘ", 1e-6},
		{"是", "ㄕˋ", 1e-2}, {"我", "ㄨㄛˇ", 1e-2},
		{"一", "ㄧ", 5e-3}, {"意", "ㄧˋ", 2e-3}, {"之一", "ㄓ ㄧ", 1e-3}, {"之意", "ㄓ ㄧˋ", 8e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func Hsu() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"今", "ㄐㄧㄣ", 2e-3}, {"天", "ㄊㄧㄢ", 3e-3}, {"今天", "ㄐㄧㄣ ㄊㄧㄢ", 2e-3}, {"天氣", "ㄊㄧㄢ ㄑㄧˋ", 1e-3},
		{"氣", "ㄑㄧˋ", 1e-3}, {"很", "ㄏㄣˇ", 5e-3}, {"好", "ㄏㄠˇ", 4e-3}, {"我", "ㄨㄛˇ", 1e-2}, {"們", "ㄇㄣ˙", 3e-3},
		{"我們", "ㄨㄛˇ ㄇㄣ˙", 4e-3}, {"去", "ㄑㄩˋ", 3e-3}, {"公園", "ㄍㄨㄥ ㄩㄢˊ", 5e-4}, {"散步", "ㄙㄢˋ ㄅㄨˋ", 4e-4},
		{"次", "ㄘˋ", 2e-3}, {"此", "ㄘˇ", 1e-3}, {"欸", "ㄟˋ", 1e-5}, {"欸", "ㄝˋ", 1e-5}, {"一", "ㄧ", 1e-2},
		{"二", "ㄦˋ", 2e-3}, {"安", "ㄢ", 1e-3}, {"哦", "ㄛˊ", 1e-4}, {"是", "ㄕˋ", 1e-2}, {"知", "ㄓ", 1e-3},
		{"想", "ㄒㄧㄤˇ", 3e-3}, {"吃", "ㄔ", 2e-3}, {"的", "ㄉㄜ˙", 3e-2}, {"這", "ㄓㄜˋ", 5e-3},
		{"欸你好", "ㄟˋ ㄋㄧˇ ㄏㄠˇ", 1e-3}, {"你", "ㄋㄧˇ", 8e-3}, {"你好", "ㄋㄧˇ ㄏㄠˇ", 2e-3}, {"國", "ㄍㄨㄛˊ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func Many() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for i, w := range []rune("是事市試式世室士視示適勢誓釋") {
		lex.Add(lexicon.Entry{Surface: string(w), Reading: zhuyin.ParseReading("ㄕˋ"), PRW: 1})
		sys.SetUni(string(w), 1e-2/float64(i+1))
	}
	return lex, sys
}

func Retype() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"想", "ㄒㄧㄤˇ", 3e-3}, {"吃", "ㄔ", 2e-3}, {"欠", "ㄑㄧㄢˋ", 1e-3}, {"喔", "ㄛ", 1e-3},
		{"國", "ㄍㄨㄛˊ", 2e-3}, {"果", "ㄍㄨㄛˇ", 1e-3}, {"格", "ㄍㄜˊ", 1e-3},
		{"一", "ㄧ", 5e-3}, {"低", "ㄉㄧ", 1e-3}, {"哈", "ㄏㄚ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}

func ZhuyinHabit() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"窩", "ㄨㄛˇ", 1e-4}, {"天", "ㄊㄧㄢ", 3e-3}, {"的", "ㄉㄜ˙", 2e-2}, {"有", "ㄧㄡˇ", 5e-3},
		{"真", "ㄓㄣ", 2e-3}, {"個", "ㄍㄜ˙", 3e-3}, {"第", "ㄉㄧˋ", 2e-3}, {"名", "ㄇㄧㄥˊ", 1e-3}, {"吃", "ㄔ", 2e-3}, {"兒", "ㄦ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	return lex, sys
}
