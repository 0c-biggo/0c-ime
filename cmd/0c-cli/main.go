// 0c-cli 是 Zuin 的第一個「平台」：在終端機裡操作完整的輸入法行為，
// 並錄製或重播協定層級的 transcript。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
	"github.com/0c-biggo/0c-ime/internal/transcript"
)

const help = `直接輸入按鍵（預設標準注音排列，-keyboard-layout eten 為倚天 41 鍵、hsu 為許氏；空白鍵是一聲），按 Enter 送出這一行的按鍵。
空行＝提交。以 : 起始的是指令：
  :c [詞長]   開候選（不給詞長則優先目前分詞）    :n ID      選候選
  :p 頁碼     換頁          :x  關閉候選            :tab       接受補全／候選內切詞長
  :bs         退格          :esc 放棄組字           :to 位置   移動游標（音節位置）
  :k 鍵名     送具名鍵：Up Down Left Right Enter Escape Delete PageUp PageDown；Ctrl+, Ctrl+. 等 Ctrl＋標點
              多排候選用方向鍵移動；表情選單啟用時 = 開啟、== 輸入等號、:tab 切顏文字
  :forget 詞  撤銷與該詞有關的學習                  :pause on|off  暫停學習
  :shift      單按 Shift 切換中英                   :caps on|off   回報 Caps Lock 狀態（-caps-lock-english 時暫時切英文）
  :learned    列出學到的個人片語                    :why       說明目前的自動近音修正（模糊音 auto）
  :q          離開
例：fup y3ru/3  → ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ      a86qi6 → ㄇㄚˊ ㄆㄛˊ      up e9  → ㄧㄣ ㄍㄞ（注意結尾空白）`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "0c-cli:", err)
		os.Exit(1)
	}
}

func run() (err error) {
	server := flag.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或與 0c-cli 同目錄的 0c-server）")
	data := flag.String("data", "testdata/toy", "資料包或 TSV 目錄（含 lexicon.tsv、lm.tsv）")
	user := flag.String("user", "", "個人資料檔（JSON）；空白表示不保存")
	replay := flag.String("replay", "", "重播 JSONL 請求檔，把快照寫到標準輸出後結束")
	record := flag.String("record", "", "把本次操作的請求錄成 JSONL")
	fuzzyPairs := flag.String("fuzzy", "", "啟用的模糊音配對，逗號分隔：z-zh、c-ch、s-sh、en-eng；預設是「僅供選字」，寫成 z-zh=auto 則另啟用自動修正；空白為全部關閉。錄製的請求要用相同的設定重播")
	mixedInput := flag.Bool("mixed-input", false, "中英混打試用；重播需使用相同開關，預設關閉")
	englishAutocomplete := flag.Bool("english-autocomplete", false, "英文模式自動補字（:shift 切英文後打英文，:tab 接受）；重播需使用相同開關，預設關閉")
	toneless := flag.Bool("toneless", false, "不打聲調也能選字（#150）：沒打聲調的音節由解碼決定，開啟時停用混打。重播需使用相同開關")
	candidateLayout := flag.String("candidate-layout", "vertical", "選字排列：vertical 或 grid")
	candidateRows := flag.Int("candidate-rows", 2, "多排一頁幾排：2、4 或 6（#474），搭配 -candidate-layout grid。重播需使用相同排數")
	emojiShortcut := flag.String("emoji-shortcut", "equals", "表情選單：off 或 equals；= 開選單，== 輸入等號，Tab 切顏文字")
	emojiEqualsFirst := flag.Bool("emoji-equals-first", true, "將 = 放在 Emoji 第一項；關閉仍可按 == 輸入等號")
	escClear := flag.Bool("esc-clear", true, "按 Esc 清除整段組字；關閉時只清未打完的注音")
	capsLockEnglish := flag.Bool("caps-lock-english", false, "Caps Lock 開著時直接打英文（用 :caps on 送）；關閉時 caps_lock 不起作用。重播需使用相同開關")
	ctrlPunct := flag.Bool("ctrl-punctuation", true, "注音模式的 Ctrl＋, . ' ; ? ! : ( ) 打全形標點（用 :k Ctrl+, 送）；關閉時交給應用程式")
	cjkDigitSpace := flag.Bool("cjk-digit-space", false, "送出時在漢字與半形數字相連處補半形空格")
	cjkLatinSpace := flag.Bool("cjk-latin-space", false, "送出時在漢字與英文字母相連處補半形空格（#273）")
	personalLearning := flag.Bool("personal-learning", true, "記住我選的字詞（#297）；關閉時照常選字（含神經選字與已學到的），只是送出不寫進個人資料。重播需使用相同開關")
	zhuyinErrorHint := flag.Bool("zhuyin-error-hint", true, "打錯注音時提示（#300）：按了聲調但讀音沒有字時不收聲調、畫面標示 [提示]，緊接著再按同一個聲調照舊原樣留下。重播需使用相同開關")
	shiftSymbolHalfwidth := flag.Bool("shift-symbol-halfwidth", false, "注音模式的 Shift＋符號鍵打半形（#258），全形改用 Ctrl＋符號或 ↓。重播需使用相同開關")
	allSymbolsHalfwidth := flag.Bool("all-symbols-halfwidth", false, "注音模式所有符號鍵打按鍵上的半形字元（#282，同設定 shift-symbol-halfwidth all），Ctrl＋標點固定開，倚天 41 鍵、漢語拼音和小鶴雙拼仍可使用聲調選填。重播需使用相同開關")
	halfwidthBackslash := flag.Bool("halfwidth-backslash", false, "反斜線鍵輸出半形反斜線")
	halfwidthUnderscore := flag.Bool("halfwidth-underscore", false, "Shift＋- 輸出半形底線")
	halfwidthDoubleQuote := flag.Bool("halfwidth-double-quote", false, "Shift＋' 輸出半形雙引號")
	advanceAfterSelect := flag.Bool("advance-after-select", false, "選字後游標移到所選詞後面（前方模式往後移一個字）。重播需使用相同開關")
	chineseCompletion := flag.Bool("chinese-completion", true, "顯示中文補全提示。重播需使用相同開關")
	autoCandidates := flag.Bool("auto-candidates", false, "組字時自動顯示候選，輸入 :n ID 選字或 :x 收起。重播需使用相同開關")
	rightAcceptsRewrite := flag.Bool("right-accepts-rewrite", false, "游標在組字最後時 → 也接受會改已打文字的建議（同音替換、次佳提示、拼字修正），同 Tab。重播需使用相同開關")
	candidateCursor := flag.String("candidate-cursor", "after", "修改字詞的位置：after（游標後方）或 before（游標前方）。重播需使用相同設定")
	outputSimplified := flag.Bool("output-simplified", false, "送出時轉成簡體字（組字與候選仍是繁體）")
	spaceSelects := flag.Bool("space-selects", true, "注音打完按空白選字；關閉時空白輸入空格、↓ 選字。重播需使用相同開關")
	selectionKeys := flag.String("selection-keys", "1234567890", "選字鍵：1234567890、1234qweras、asdfghjkl;、qwerasdfzx 或 asdfzxcvbn（數字仍照位置選字）。重播需使用相同選字鍵")
	keyboardLayout := flag.String("keyboard-layout", "standard", "鍵盤排列：standard、eten（倚天 41 鍵，符號表按 = 開 Emoji）、hsu（許氏，停用混打）、pinyin（漢語拼音，停用混打）或 xiaohe（小鶴雙拼，停用混打）。重播需使用相同排列")
	flag.Parse()

	var opts nativeinput.Options
	opts.MixedInput = *mixedInput
	opts.EnglishAutocomplete = *englishAutocomplete
	if *candidateLayout != "vertical" && *candidateLayout != "grid" {
		return fmt.Errorf("未知選字排列 %q", *candidateLayout)
	}
	if *emojiShortcut != "off" && *emojiShortcut != "equals" {
		return fmt.Errorf("未知表情快捷鍵 %q", *emojiShortcut)
	}
	if *candidateLayout == "grid" {
		opts.CandidateColumns = 5
	}
	if !slices.Contains([]int{2, 4, 6}, *candidateRows) {
		return fmt.Errorf("未知的多排排數 %d（2、4、6）", *candidateRows)
	}
	opts.CandidateRows = *candidateRows
	opts.DisableEmoji = *emojiShortcut == "off"
	opts.HideEquals = !*emojiEqualsFirst
	opts.EscKeepComposition = !*escClear
	opts.SpaceInsertsSpace = !*spaceSelects
	opts.AdvanceAfterSelect = *advanceAfterSelect
	opts.ChineseCompletionOff = !*chineseCompletion
	opts.AutoCandidates = *autoCandidates
	opts.RightAcceptsRewrite = *rightAcceptsRewrite
	if *candidateCursor != "after" && *candidateCursor != "before" {
		return fmt.Errorf("未知的修改字詞位置 %q（before、after）", *candidateCursor)
	}
	opts.CandidateBeforeCursor = *candidateCursor == "before"
	opts.CtrlPunct = *ctrlPunct || *allSymbolsHalfwidth
	opts.ShiftSymbolHalfwidth = *shiftSymbolHalfwidth || *allSymbolsHalfwidth
	opts.AllSymbolsHalfwidth = *allSymbolsHalfwidth
	opts.HalfwidthBackslash = *halfwidthBackslash
	opts.HalfwidthUnderscore = *halfwidthUnderscore
	opts.HalfwidthDoubleQuote = *halfwidthDoubleQuote
	opts.CJKLatinSpace = *cjkLatinSpace
	opts.CJKDigitSpace = *cjkDigitSpace
	opts.ZhuyinErrorHint = *zhuyinErrorHint
	opts.NoLearning = !*personalLearning
	opts.CapsLockEnglish = *capsLockEnglish
	opts.OutputSimplified = *outputSimplified
	if !slices.Contains([]string{"1234567890", "1234qweras", "asdfghjkl;", "qwerasdfzx", "asdfzxcvbn"}, *selectionKeys) {
		return fmt.Errorf("未知選字鍵 %q", *selectionKeys)
	}
	opts.SelectionKeys = *selectionKeys
	kb, ok := layout.ByName(*keyboardLayout)
	if !ok {
		return fmt.Errorf("未知鍵盤排列 %q（standard、eten、hsu、pinyin、xiaohe）", *keyboardLayout)
	}
	opts.Layout = kb.Name()
	opts.Toneless = *toneless && (!opts.AllSymbolsHalfwidth || kb == layout.ETen || layout.PinyinFamily(kb))
	var config fuzzy.Config
	for _, id := range strings.FieldsFunc(*fuzzyPairs, func(r rune) bool { return r == ',' }) {
		id, mode, _ := strings.Cut(strings.TrimSpace(id), "=")
		p, ok := fuzzy.ParsePair(id)
		if !ok {
			return fmt.Errorf("未知的模糊音配對 %q", id)
		}
		m := fuzzy.Select
		if mode != "" {
			if m, ok = fuzzy.ParseMode(mode); !ok {
				return fmt.Errorf("未知的模糊音模式 %q（off、select、auto）", mode)
			}
		}
		config = config.With(p, m)
	}
	opts.SetFuzzy(config)
	opts.Replay = *replay != ""
	input, err := nativeinput.Open(*server, *data, *user, opts)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	if opts.Replay {
		f, err := os.Open(*replay)
		if err != nil {
			return err
		}
		defer f.Close()
		return transcript.Replay(f, os.Stdout, input.Do)
	}

	var rec *os.File
	if *record != "" {
		rec, err = os.Create(*record)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, rec.Close()) }()
		if *mixedInput {
			fmt.Fprintln(rec, "# 重播需要相同的混打設定：0c-cli -mixed-input")
		}
		if *englishAutocomplete {
			fmt.Fprintln(rec, "# 重播需要相同的英文自動補字設定：0c-cli -english-autocomplete")
		}
		if *capsLockEnglish {
			fmt.Fprintln(rec, "# 重播需要相同的 Caps Lock 設定：0c-cli -caps-lock-english")
		}
		if *toneless {
			fmt.Fprintln(rec, "# 重播需要相同的聲調選填設定：0c-cli -toneless")
		}
		if *shiftSymbolHalfwidth {
			fmt.Fprintln(rec, "# 重播需要相同的 Shift＋符號設定：0c-cli -shift-symbol-halfwidth")
		}
		if *allSymbolsHalfwidth {
			fmt.Fprintln(rec, "# 重播需要相同的標點寬度設定：0c-cli -all-symbols-halfwidth")
		}
		if *halfwidthBackslash {
			fmt.Fprintln(rec, "# 重播需要相同的反斜線設定：0c-cli -halfwidth-backslash")
		}
		if *halfwidthUnderscore {
			fmt.Fprintln(rec, "# 重播需要相同的底線設定：0c-cli -halfwidth-underscore")
		}
		if *halfwidthDoubleQuote {
			fmt.Fprintln(rec, "# 重播需要相同的雙引號設定：0c-cli -halfwidth-double-quote")
		}
		if *advanceAfterSelect {
			fmt.Fprintln(rec, "# 重播需要相同的選字後游標設定：0c-cli -advance-after-select")
		}
		if !*chineseCompletion {
			fmt.Fprintln(rec, "# 重播需要相同的中文補全設定：0c-cli -chinese-completion=false")
		}
		if *autoCandidates {
			fmt.Fprintln(rec, "# 重播需要相同的自動候選設定：0c-cli -auto-candidates")
		}
		if *rightAcceptsRewrite {
			fmt.Fprintln(rec, "# 重播需要相同的 → 接受改字建議設定：0c-cli -right-accepts-rewrite")
		}
		if opts.CandidateBeforeCursor {
			fmt.Fprintln(rec, "# 重播需要相同的修改字詞位置：0c-cli -candidate-cursor before")
		}
		if *outputSimplified {
			fmt.Fprintln(rec, "# 重播需要相同的簡體輸出設定：0c-cli -output-simplified")
		}
		if *cjkLatinSpace {
			fmt.Fprintln(rec, "# 重播需要相同的中英文空格設定：0c-cli -cjk-latin-space")
		}
		if *cjkDigitSpace {
			fmt.Fprintln(rec, "# 重播需要相同的中文數字空格設定：0c-cli -cjk-digit-space")
		}
		if !*zhuyinErrorHint {
			fmt.Fprintln(rec, "# 重播需要相同的打錯注音提示設定：0c-cli -zhuyin-error-hint=false")
		}
		if !*personalLearning {
			fmt.Fprintln(rec, "# 重播需要相同的學習設定：0c-cli -personal-learning=false")
		}
		if !*spaceSelects {
			fmt.Fprintln(rec, "# 重播需要相同的空白鍵設定：0c-cli -space-selects=false")
		}
		if *candidateLayout == "grid" {
			fmt.Fprintf(rec, "# 重播需要相同的選字排列和排數：0c-cli -candidate-layout grid -candidate-rows %d\n", *candidateRows)
		}
		if *selectionKeys != "1234567890" {
			fmt.Fprintf(rec, "# 重播需要相同的選字鍵：0c-cli -selection-keys '%s'\n", *selectionKeys)
		}
		if kb != layout.Standard {
			fmt.Fprintf(rec, "# 重播需要相同的鍵盤排列：0c-cli -keyboard-layout %s\n", *keyboardLayout)
		}
		if key := config.Key(); key != "" {
			fmt.Fprintf(rec, "# 重播需要相同的模糊音設定：0c-cli -fuzzy %s\n", *fuzzyPairs) // 重播時 # 行是註解
		}
	}
	mode := proto.ModeZhuyin
	do := func(r proto.Request) error {
		if rec != nil {
			if err := json.NewEncoder(rec).Encode(r); err != nil {
				return err
			}
		}
		snap, err := input.Do(r)
		if err != nil {
			return err
		}
		render(snap)
		if snap.Mode != mode {
			mode = snap.Mode
			fmt.Printf("  〔%s〕\n", map[string]string{proto.ModeZhuyin: "注音", proto.ModeEnglish: "英文"}[mode])
		}
		return nil
	}

	fmt.Println("靈犀注音（0c）CLI。輸入 :help 看說明。")
	in := bufio.NewScanner(os.Stdin)
	for fmt.Print("> "); in.Scan(); fmt.Print("> ") {
		line := in.Text()
		switch {
		case line == "":
			if err := do(proto.Request{Type: proto.Commit}); err != nil {
				return err
			}
		case !strings.HasPrefix(line, ":") || strings.TrimSpace(line[1:]) == "": // 只有「:」（Shift＋; 的標點）照字面送
			for _, k := range line {
				if err := do(proto.Request{Type: proto.Key, Key: string(k)}); err != nil {
					return err
				}
			}
		default:
			f := strings.Fields(line[1:])
			arg := func() string {
				if len(f) > 1 {
					return f[1]
				}
				return ""
			}
			num := func() int { n, _ := strconv.Atoi(arg()); return n }
			var req proto.Request
			switch f[0] {
			case "q":
				return nil
			case "help":
				fmt.Println(help)
				continue
			case "c":
				req = proto.Request{Type: proto.Candidates, Length: num()}
			case "n":
				req = proto.Request{Type: proto.Select, Index: num()}
			case "p":
				req = proto.Request{Type: proto.Page, Index: num()}
			case "x":
				req = proto.Request{Type: proto.Close}
			case "tab":
				req = proto.Request{Type: proto.Key, Key: proto.KeyTab}
			case "k":
				req = proto.Request{Type: proto.Key, Key: arg()}
			case "bs":
				req = proto.Request{Type: proto.Backspace}
			case "esc":
				req = proto.Request{Type: proto.Cancel}
			case "to":
				req = proto.Request{Type: proto.Cursor, To: num()}
			case "forget":
				req = proto.Request{Type: proto.Forget, Word: arg()}
			case "pause":
				req = proto.Request{Type: proto.Pause, On: arg() == "on"}
			case "shift":
				req = proto.Request{Type: proto.Toggle}
			case "caps":
				req = proto.Request{Type: proto.CapsLock, On: arg() == "on"}
			case "why":
				changes, err := input.AutoChanges()
				if err != nil {
					return err
				}
				if len(changes) == 0 {
					fmt.Println("  目前沒有自動近音修正")
				}
				for _, c := range changes {
					fmt.Println("  " + c.String())
				}
				continue
			case "learned":
				words, err := input.Learned()
				if err != nil {
					return err
				}
				fmt.Println("  個人片語：", strings.Join(words, "、"))
				continue
			default:
				fmt.Println("  不認得的指令；:help 看說明")
				continue
			}
			if err := do(req); err != nil {
				return err
			}
		}
	}
	return in.Err()
}

// render 把快照畫成一行：⟦鎖定⟧ ~修正~ 前綴… (未完成符號) ｜游標 ░補全建議
func render(s proto.Snapshot) {
	if s.Commit != "" {
		fmt.Printf("  ⏎ 提交：%s\n", s.Commit)
	}
	for _, n := range s.Notices {
		fmt.Printf("  ※ %s\n", n)
	}
	if len(s.Preedit) == 0 && s.Candidates == nil {
		return
	}
	var b strings.Builder
	pos := 0
	for _, g := range s.Preedit {
		open, close := "", ""
		switch g.Style {
		case proto.StyleLocked:
			open, close = "⟦", "⟧"
		case proto.StyleCorrected:
			open, close = "~", "~"
		case proto.StylePartial:
			close = "…"
		case proto.StylePending, proto.StyleReading:
			open, close = "(", ")"
		}
		b.WriteString(open)
		for _, r := range g.Text {
			if pos == s.Cursor.Rune {
				b.WriteString("｜")
			}
			b.WriteRune(r)
			pos++
		}
		b.WriteString(close)
	}
	if pos == s.Cursor.Rune {
		b.WriteString("｜")
	}
	if s.Bell { // #300：打錯注音時提示，外殼嗶一聲或標示注音
		b.WriteString("  [提示]")
	}
	if h := s.ReadingHint; h != nil { // #162：空白出中文的讀音，Enter 留數字
		b.WriteString("  [空白 " + h.Text + "]")
	}
	if s.Suggestion != "" {
		name, command := "Tab", ":tab"
		if s.SuggestionKey == proto.KeyRight {
			name, command = "→", ":k Right"
		}
		if s.SuggestionEdit != nil {
			b.WriteString("  [" + name + "] " + s.Suggestion + "  (" + command + " 接受，Esc 取消預覽)")
		} else {
			b.WriteString("░" + s.Suggestion + "  (" + command + " 接受)")
		}
	}
	fmt.Printf("  %s\n", b.String())
	if c := s.Candidates; c != nil {
		var items []string
		for i, it := range c.Items {
			label := fmt.Sprintf("%d.%s", it.ID, it.Text)
			if it.Note != "" {
				label += "〔" + it.Note + "〕"
			}
			if i == c.Highlight {
				label = "【" + label + "】"
			}
			items = append(items, label)
		}
		if c.Preview {
			fmt.Println("  :n ID 選字 · :x 收起")
		} else if c.Title != "" {
			fmt.Printf("  %s\n", c.Title)
		}
		if c.Columns > 1 {
			fmt.Printf("  候選（第 %d/%d 頁，:n ID 選取）：\n", c.Page+1, c.Pages)
			for start := 0; start < len(items); start += c.Columns {
				fmt.Printf("    %s\n", strings.Join(items[start:min(start+c.Columns, len(items))], "    "))
			}
		} else {
			fmt.Printf("  候選（第 %d/%d 頁，位置 %d 起 %d 字）：%s\n", c.Page+1, c.Pages, c.Start, c.Length, strings.Join(items, " "))
		}
	}
}
