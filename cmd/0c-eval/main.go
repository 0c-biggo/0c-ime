// 0c-eval 量測資料包的選詞品質、逐鍵行為、延遲與記憶體。
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "0c-eval:", err)
		os.Exit(1)
	}
}

func run(args []string) (retErr error) {
	fs := flag.NewFlagSet("0c-eval", flag.ContinueOnError)
	server := fs.String("server", "", "C 版 0c-server 路徑（預設與工具同目錄）")
	data := fs.String("data", "build/data", "資料包目錄")
	referenceData := fs.String("reference-data", "", "固定參考標音的資料包；比較詞庫／詞頻版本時使用同一份（預設同 -data）")
	sentences := fs.String("sentences", "data/raw/cv/*.txt", "評測句子（glob）")
	limit := fs.Int("limit", 3000, "評測片段數上限（隨機抽樣，seed 固定）")
	cases := fs.String("cases", "testdata/cases", "田野案例目錄")
	quiet := fs.Bool("summary", false, "只印一行摘要")
	cpuprof := fs.String("cpuprofile", "", "把 Go 評測端的 CPU 剖析寫到檔案")
	split := fs.String("split", "test", "句子片段的子集：dev（調參用，約 1/5）、test（報告用）、all")
	mu := fs.Float64("mu", -1, "系統 bigram 與 unigram 的內插權重（預設 0.7）")
	minConf := fs.Float64("minconf", -1, "Tab 補全的信心門檻（預設 0.4）")
	attentionCost := fs.Float64("attention-cost", -1, "檢視補全的等效按鍵成本（0 停用效益門檻）")
	rewritePrefix := fs.Bool("rewrite-prefix", false, "實驗：主動顯示同音替換預覽（預設只由 Tab 要求）")
	rewriteConf := fs.Float64("rewrite-minconf", -1, "同音替換的條件信心門檻（預設 0.7）")
	beam := fs.Int("beam", -1, "每個位置展開的有上下文狀態上限（預設 8）")
	errFile := fs.String("errors", "", "把所有錯誤片段（參考、輸出、錯誤類型）寫到檔案")
	cont := fs.Float64("continue", -1, "尾端「還會繼續打」的權重 γ（預設 0.5）")
	reportFile := fs.String("report", "", "輸出含版本、資料雜湊與逐鍵回改分類的 JSON 報告")
	separate := fs.Bool("separate-continuation", true, "完整詞與未完成長詞分開競爭（false 可重跑舊前綴公式）")
	vocabFile := fs.String("vocab", "", "載入自訂詞彙檔（vocab.json），量自訂詞對一般句子的影響（#122）")
	vocabAdd := fs.Bool("vocab-add", false, "逐批加入 -vocab 的有效詞，沿用手動加詞的學習規則")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *mu < 0 {
		*mu = 0.7
	}
	if *mu > 1 {
		return errors.New("-mu 必須介於 0 和 1 之間")
	}
	if *cpuprof != "" {
		f, err := os.Create(*cpuprof)
		if err != nil {
			return err
		}
		defer func() { retErr = errors.Join(retErr, f.Close()) }()
		if err := pprof.StartCPUProfile(f); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
	}

	runtime.GC()
	start := time.Now()
	lex, sys, err := datapack.OpenCompact(*data)
	if err != nil {
		return err
	}
	rd := eval.NewReader(lex, sys)
	eng, err := nativeinput.OpenEvaluator(*server, *data)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, eng.Close()) }()
	var vocab []byte
	if *vocabFile != "" {
		vocab, err = os.ReadFile(*vocabFile)
		if err != nil {
			return err
		}
	}
	opt := eng.DefaultOptions()
	opt.SeparateContinuation = *separate
	opt.Suggest.RewritePrefix = *rewritePrefix
	if *minConf >= 0 {
		opt.Suggest.MinConf = *minConf
	}
	if *attentionCost >= 0 {
		opt.Suggest.AttentionCost = *attentionCost
	}
	if *rewriteConf >= 0 {
		opt.Suggest.MinRewriteConf = *rewriteConf
	}
	if *beam >= 0 {
		opt.Beam = *beam
	}
	if *cont >= 0 {
		opt.Continue = *cont
	}
	if err := eng.Tune(opt, *mu, vocab, *vocabAdd); err != nil {
		return fmt.Errorf("初始化評測（自訂詞檔 %q）：%w", *vocabFile, err)
	}
	loadTime := time.Since(start)
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	if *referenceData != "" {
		referenceLex, referenceLM, err := datapack.OpenCompact(*referenceData)
		if err != nil {
			return err
		}
		rd = eval.NewReader(referenceLex, referenceLM)
	}
	// ---------------------------------------------------------------- 句子
	var chunks []string
	files, err := filepath.Glob(*sentences)
	if err != nil {
		return err
	}
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			chunks = append(chunks, eval.Chunks(sc.Text(), 2)...)
		}
		if err := errors.Join(sc.Err(), f.Close()); err != nil {
			return err
		}
	}
	sort.Strings(chunks)
	chunks = dedupe(chunks)
	chunks = eval.Split(chunks, *split)
	rand.New(rand.NewSource(1)).Shuffle(len(chunks), func(i, j int) { chunks[i], chunks[j] = chunks[j], chunks[i] })
	ty := eval.NewTypist(eng.Do)
	if err := eng.Err(); err != nil {
		return err
	}
	var n, right, rightForm, chars, edits, uncovered, stableSum, rewrites int
	var stableRatio float64
	var wrong []string
	var searchErr, modelErr int
	var errOut *bufio.Writer
	if *errFile != "" {
		f, err := os.Create(*errFile)
		if err != nil {
			return err
		}
		errOut = bufio.NewWriter(f)
		defer func() { retErr = errors.Join(retErr, errOut.Flush(), f.Close()) }()
	}
	for _, c := range chunks {
		if n >= *limit {
			break
		}
		reading, words, ok := rd.Segment(c)
		if !ok {
			uncovered++
			continue
		}
		final, stable, rw := ty.Replay(c, reading)
		if err := eng.Err(); err != nil {
			return err
		}
		n++
		chars += len([]rune(c))
		e := eval.EditDistance(c, final)
		edits += e
		if e == 0 {
			right++
		}
		if formFold(c) == formFold(final) {
			rightForm++
		} else {
			// 以參考斷詞鎖住每個詞，求正確答案在模型下的分數；比輸出高就是搜尋錯誤
			outScore, refScore, err := eng.Compare(reading, words)
			if err != nil {
				return err
			}
			kind := "模型"
			if refScore > outScore+1e-9 {
				kind = "搜尋"
				searchErr++
			} else {
				modelErr++
			}
			if len(wrong) < 25 {
				wrong = append(wrong, fmt.Sprintf("%s → %s（%s）", c, final, kind))
			}
			if errOut != nil {
				fmt.Fprintf(errOut, "%s\t%s\t%s\t%s\t%.2f\n", c, final, kind, strings.Join(words, " "), refScore-outScore)
			}
		}
		stableSum += stable
		stableRatio += float64(stable) / float64(len(reading))
		rewrites += rw
	}

	// ---------------------------------------------------------------- 田野案例
	type fc struct{ id, typed, alt, want, layer string }
	var fcs []fc
	if err := readTSV(filepath.Join(*cases, "field_cases.tsv"), 6, func(f []string) {
		fcs = append(fcs, fc{f[0], f[1], f[2], f[3], f[5]})
	}); err != nil {
		return err
	}
	var fieldLines []string
	fieldPass := 0
	for _, c := range fcs {
		got := typeAll(ty, c.typed)
		res := "✓"
		if got != c.want {
			res = "✗"
		} else {
			fieldPass++
		}
		line := fmt.Sprintf("  %s %-4s %-24s → %-8s 應為 %-8s [%s]", res, c.id, c.typed, got, c.want, c.layer)
		if c.alt != "" {
			if alt := typeAll(ty, c.alt); alt != c.want {
				line += fmt.Sprintf("（另一打法 %s → %s）", c.alt, alt)
			}
		}
		if err := eng.Err(); err != nil {
			return err
		}
		fieldLines = append(fieldLines, line)
	}

	// ---------------------------------------------------------------- 易混字
	type cp struct{ id, set, a, ansA, b, ansB string }
	var cps []cp
	if err := readTSV(filepath.Join(*cases, "confusion_pairs.tsv"), 7, func(f []string) {
		cps = append(cps, cp{f[0], f[1], f[3], f[4], f[5], f[6]})
	}); err != nil {
		return err
	}
	var confTotal, confFull, confNow int
	var confLines []string
	for _, c := range cps {
		for _, side := range [][2]string{{c.a, c.ansA}, {c.b, c.ansB}} {
			text := strings.Replace(side[0], "＿", side[1], 1)
			before, _, found := strings.Cut(side[0], "＿")
			if !found {
				return fmt.Errorf("易混字案例 %s 缺少空格記號", c.id)
			}
			at := len([]rune(before))
			var hanOnly []rune
			pos := -1
			for i, r := range []rune(text) {
				if i == at {
					pos = len(hanOnly)
				}
				if eval.IsHan(r) {
					hanOnly = append(hanOnly, r)
				}
			}
			reading, ok := rd.Annotate(string(hanOnly))
			if !ok || pos < 0 || pos+len([]rune(side[1])) > len(reading) {
				confLines = append(confLines, fmt.Sprintf("  ? %s %s：無法標音", c.id, text))
				continue
			}
			confTotal++
			n := len([]rune(side[1]))
			full := typeReading(ty, reading)
			now := typeShown(ty, reading[:pos+n])
			if err := eng.Err(); err != nil {
				return err
			}
			okFull := sub(full, pos, n) == side[1]
			okNow := sub(now, pos, n) == side[1]
			if okFull {
				confFull++
			}
			if okNow {
				confNow++
			}
			if !okFull || !okNow {
				confLines = append(confLines, fmt.Sprintf("  %s %s：整句 %s／打到當下 %s", c.id, text, mark(okFull, full), mark(okNow, now)))
			}
		}
	}

	// ---------------------------------------------------------------- 報告
	if *referenceData != "" {
		fmt.Printf("參考標音資料包：%s\n", *referenceData)
	}
	rss := vmRSS(os.Getpid()) + "；C 引擎 RSS " + vmRSS(eng.ProcessID())
	pct := func(p float64) string { return eval.Percentile(ty.Latency, p).Round(time.Microsecond).String() }
	if *reportFile != "" {
		if err := eval.WriteReport(*reportFile, map[string]any{
			"runtime": eval.NativeProvenance(*data, eng.ServerPath()), "reference": eval.ProvenanceData(*referenceData, *data),
			"split": *split, "segments": n, "characters": chars, "correct": right, "edits": edits,
			"rewrites": ty.Rewrites, "options": opt, "mu": *mu, "personal_loaded": false,
			"tab": ty.Tab, "latency": map[string]string{"p50": pct(50), "p95": pct(95), "p99": pct(99), "max": pct(100)},
			"field_pass": fieldPass, "field_total": len(fcs), "uncovered": uncovered,
		}); err != nil {
			return err
		}
	}
	if *quiet {
		fmt.Printf("%s[%s]\t片段 %d\t整段正確 %.1f%%（詞形同 %.1f%%）\t錯誤 模型 %d 搜尋 %d\tCER %.2f%%\t穩定 %.2f\t回改/百字 %.1f\t田野 %d/%d\t易混 整句 %d/%d 當下 %d/%d\tp50 %s p99 %s\n",
			*data, *split, n, 100*float64(right)/float64(n), 100*float64(rightForm)/float64(n), modelErr, searchErr, 100*float64(edits)/float64(chars), stableRatio/float64(n),
			100*float64(rewrites)/float64(chars), fieldPass, len(fcs), confFull, confTotal, confNow, confTotal, pct(50), pct(99))
		return nil
	}
	fmt.Printf("== 資料包 %s\n詞條 %d；載入 %v；Go 堆積 %.1f MiB；RSS %s\n\n", *data, lex.Len(), loadTime.Round(time.Millisecond), float64(ms.HeapAlloc)/(1<<20), rss)
	fmt.Printf("== 句子片段（Common Voice zh-TW，%s 子集，%d 段，%d 字；無法以詞庫標音而略過 %d 段）\n", *split, n, chars, uncovered)
	fmt.Printf("整段首選正確：%.1f%%（%d/%d）；視詞形變體（台／臺等）為相同：%.1f%%\nCER：%.2f%%\n",
		100*float64(right)/float64(n), right, n, 100*float64(rightForm)/float64(n), 100*float64(edits)/float64(chars))
	fmt.Printf("首次穩定正確位置：平均在第 %.1f 個音節、占全長 %.2f（越小越早正確）\n每百字回改：%.1f 字\n", float64(stableSum)/float64(n), stableRatio/float64(n), 100*float64(rewrites)/float64(chars))
	tb := ty.Tab
	fmt.Printf("逐音節回改分類：比較 %d 個既有位置；正確→錯誤 %d、錯誤→正確 %d、錯誤→其他錯誤 %d\n", ty.Rewrites.Compared, ty.Rewrites.CorrectToWrong, ty.Rewrites.WrongToCorrect, ty.Rewrites.WrongToWrong)
	fmt.Printf("Tab 補全：每百音節出現 %.1f 次建議，其中正確 %.0f%%；接受正確建議可省 %.1f%% 的按鍵（%.1f%% 的音節）\n",
		100*float64(tb.Shown)/float64(max(1, tb.Syllables)), 100*float64(tb.Correct)/float64(max(1, tb.Shown)),
		100*float64(tb.SavedKeys)/float64(max(1, tb.Keys)), 100*float64(tb.SavedSyllables)/float64(max(1, tb.Syllables)))
	fmt.Printf("錯誤類型：模型錯誤 %d（模型認為輸出比正確答案好）、搜尋錯誤 %d（正確答案分數較高，但搜尋漏掉了）\n", modelErr, searchErr)
	fmt.Println("錯誤例（參考 → 輸出；不含只差詞形變體者）：")
	for _, w := range wrong {
		fmt.Println("  " + w)
	}
	fmt.Printf("\n== 延遲（%d 個請求，每個注音符號一個）\np50 %s  p95 %s  p99 %s  最大 %s\n", len(ty.Latency), pct(50), pct(95), pct(99), pct(100))
	fmt.Printf("\n== 田野案例：%d/%d 首選正確（未學習的全新使用者）\n", fieldPass, len(fcs))
	for _, l := range fieldLines {
		fmt.Println(l)
	}
	fmt.Printf("\n== 易混字（%d 句）：整句打完 %d/%d，打到該字當下 %d/%d\n", confTotal, confFull, confTotal, confNow, confTotal)
	for _, l := range confLines {
		fmt.Println(l)
	}
	return nil
}

// formFold 把常見的詞形變體折成同一字，供「只差詞形」的判斷（docs/13 詞形變體）。
// 清單刻意很短：只收台灣兩種寫法都通行、輸入法選哪個都不算錯的字。
var formFold = strings.NewReplacer("臺", "台", "裏", "裡", "峯", "峰", "綫", "線").Replace

func sub(s string, pos, n int) string {
	r := []rune(s)
	if pos+n > len(r) {
		return ""
	}
	return string(r[pos : pos+n])
}

func mark(ok bool, s string) string {
	if ok {
		return "✓"
	}
	return "✗" + s
}

// typeReading 打完並提交，回傳提交的文字（使用者打完就是要這個結果）。
func typeReading(ty *eval.Typist, r []zhuyin.Syllable) string {
	for _, s := range r {
		ty.Type(s)
	}
	return ty.Commit()
}

// typeShown 打完但不提交，回傳組字區顯示的文字（打到當下看到的樣子）。
func typeShown(ty *eval.Typist, r []zhuyin.Syllable) string {
	var out string
	for _, s := range r {
		out = ty.Type(s).Text()
	}
	ty.Cancel()
	return out
}

func typeAll(ty *eval.Typist, reading string) string {
	return typeReading(ty, zhuyin.ParseReading(reading))
}

func readTSV(p string, columns int, fn func([]string)) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for first := true; sc.Scan(); first = false {
		if first || strings.HasPrefix(sc.Text(), "#") || sc.Text() == "" {
			continue
		}
		fields := strings.Split(sc.Text(), "\t")
		if len(fields) < columns {
			return fmt.Errorf("%s 欄位不足：%q", p, sc.Text())
		}
		fn(fields)
	}
	return sc.Err()
}

func dedupe(xs []string) []string {
	out := xs[:0]
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

func vmRSS(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return "（無法取得）"
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "VmRSS:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return "?"
}
