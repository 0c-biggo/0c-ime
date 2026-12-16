// 0c-personal-eval 載入一份個人資料（user.json 副本），逐音節打一組文字並統計整段正確率與字錯率，
// 用來比較個人化參數對「使用者之後寫的文字」與一般文字的影響。只讀個人檔、不學習、不寫回。
//
// 案例來源二選一或並用：
//   - -cases：TSV，每行「類別<TAB>文字」。
//   - -future 舊檔,新檔：取新檔裡在舊檔之後更新過的詞對（EvidenceByContext），句首詞為 future-start，
//     前後兩詞為 future-pair；用舊檔當個人資料時即為「預測之後寫的文字」的保留測試。
//
// -advance-days 把個人資料的時間往後推（照常衰減），-prune 再套用清理（issue #129），
// 用來比較同一時點清理前後的結果；-stats 印出各類資料筆數與存檔大小（不含文字）。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

type kase struct{ Cat, Text string }

type result struct {
	Cat  string `json:"cat"`
	Want string `json:"want"`
	Got  string `json:"got"`
	Dist int    `json:"dist"`
	// Tab 補全（只看建議、不接受）：顯示次數、其中正確的次數、接受正確建議可省的按鍵與總按鍵。
	Shown   int `json:"shown"`
	Correct int `json:"correct"`
	Saved   int `json:"saved"`
	Keys    int `json:"keys"`
}

// 所有舊格式轉換與驗證都由 C 完成。Go 僅讀取保留測試需要的時間與詞對。
func readStore(e *nativeinput.Evaluator, path string) (int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return e.Restore(b, -1)
}

func han(s string) bool {
	for _, r := range s {
		if !zhuyin.IsHan(r) {
			return false
		}
	}
	return s != ""
}

func futureCases(input *nativeinput.Evaluator, oldPath, newPath string) ([]kase, error) {
	cutoff, err := readStore(input, oldPath)
	if err != nil {
		return nil, err
	}
	if _, err := readStore(input, newPath); err != nil {
		return nil, err
	}
	raw, err := input.Store()
	if err != nil {
		return nil, err
	}
	var cur struct {
		EvidenceByContext map[string]struct{ Updated int64 }
	}
	if err := json.Unmarshal(raw, &cur); err != nil {
		return nil, err
	}
	var out []kase
	for k, e := range cur.EvidenceByContext {
		left, w, _ := strings.Cut(k, "\t")
		if e.Updated <= cutoff || !han(w) {
			continue
		}
		switch {
		case left == lm.BOS:
			out = append(out, kase{"future-start", w})
		case han(left):
			out = append(out, kase{"future-pair", left + w})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cat+out[i].Text < out[j].Cat+out[j].Text })
	return out, nil
}

func readCases(path string) ([]kase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []kase
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if cat, text, ok := strings.Cut(sc.Text(), "\t"); ok && text != "" {
			out = append(out, kase{cat, text})
		}
	}
	return out, sc.Err()
}

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) (retErr error) {
	fs := flag.NewFlagSet("0c-personal-eval", flag.ContinueOnError)
	server := fs.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	data := fs.String("data", "build/data", "資料包目錄")
	user := fs.String("user", "", "個人資料檔（唯讀）；空白為不帶個人資料")
	casesFile := fs.String("cases", "", "案例 TSV：類別<TAB>文字")
	future := fs.String("future", "", "舊個人檔,新個人檔：取新檔在舊檔之後更新的詞對當案例")
	typePrior := fs.Float64("type-prior", -1, "覆寫後接詞多樣性的先驗權重；負值為預設")
	workers := fs.Int("workers", 8, "平行引擎數")
	details := fs.String("details", "", "每個案例的結果 JSONL（不覆蓋既有檔案；含個人文字，只留本機）")
	advanceDays := fs.Float64("advance-days", 0, "評測前把個人資料時間往後推幾天（照常衰減）")
	prune := fs.Bool("prune", false, "評測前套用個人資料清理（在 -advance-days 之後）")
	pruneShare := fs.Float64("prune-share", -1, "覆寫 PrunePolicy.Share；負值為預設")
	pruneMargin := fs.Float64("prune-margin", -1, "覆寫 PrunePolicy.Margin；負值為預設")
	pruneMaxPairs := fs.Int("prune-max-pairs", -1, "覆寫 PrunePolicy.MaxPairs；負值為預設")
	pruneMaxEvidence := fs.Int("prune-max-evidence", -1, "覆寫 PrunePolicy.MaxEvidence；負值為預設")
	pruneEvidence := fs.Float64("prune-evidence", -1, "覆寫 PrunePolicy.Evidence；負值為預設")
	stats := fs.Bool("stats", false, "印出個人資料各類筆數與存檔大小（不含文字）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var cases []kase
	if *casesFile != "" {
		c, err := readCases(*casesFile)
		if err != nil {
			return err
		}
		cases = append(cases, c...)
	}
	var e *nativeinput.Evaluator
	if *future != "" || *user != "" {
		var err error
		e, err = nativeinput.OpenEvaluator(*server, *data)
		if err != nil {
			return err
		}
		defer func() { retErr = errors.Join(retErr, e.Close()) }()
	}
	if *future != "" {
		oldPath, newPath, ok := strings.Cut(*future, ",")
		if !ok {
			return errors.New("-future 需要「舊檔,新檔」")
		}
		c, err := futureCases(e, oldPath, newPath)
		if err != nil {
			return err
		}
		cases = append(cases, c...)
	}
	if len(cases) == 0 && !*stats {
		return errors.New("沒有案例：指定 -cases 或 -future")
	}
	var base []byte
	if *user != "" {
		now, err := readStore(e, *user)
		if err != nil {
			return err
		}
		if *advanceDays > 0 {
			if err := e.Advance(now + int64(*advanceDays*86400)); err != nil {
				return err
			}
		}
		if *prune {
			policy := nativeinput.PrunePolicy{Share: *pruneShare, Margin: *pruneMargin, Evidence: *pruneEvidence, MaxPairs: *pruneMaxPairs, MaxEvidence: *pruneMaxEvidence}
			started := time.Now()
			pruned, err := e.Prune(policy)
			if err != nil {
				return err
			}
			fmt.Printf("清理：%+v（%v）\n", pruned, time.Since(started).Round(time.Millisecond))
		}
		base, err = e.Store()
		if err != nil {
			return err
		}
		if *stats {
			if err := printStats(base); err != nil {
				return err
			}
		}
	}
	if e != nil {
		if err := e.Close(); err != nil {
			return err
		}
	}
	if len(cases) == 0 {
		return nil
	}
	lex, sys, err := datapack.OpenCompact(*data)
	if err != nil {
		return err
	}
	reader := eval.NewReader(lex, sys)
	setup := func(input *nativeinput.Evaluator) error {
		_, err := input.Restore(base, *typePrior)
		return err
	}
	results, err := nativeinput.Evaluate(*server, *data, *workers, cases, setup, func(input *nativeinput.Evaluator, c kase) ([]result, error) {
		syls, ok := reader.Annotate(c.Text)
		if !ok {
			return nil, nil
		}
		t := eval.Typist{Send: input.Do}
		got, _, _ := t.Replay(c.Text, syls)
		return []result{{c.Cat, c.Text, got, eval.EditDistance(c.Text, got), t.Tab.Shown, t.Tab.Correct, t.Tab.SavedKeys, t.Tab.Keys}}, nil
	})
	if err != nil {
		return err
	}

	type agg struct{ n, exact, dist, chars, shown, correct, saved, keys int }
	by := map[string]*agg{}
	var w *json.Encoder
	if *details != "" {
		f, err := os.OpenFile(*details, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		buf := bufio.NewWriter(f)
		w = json.NewEncoder(buf)
		defer func() {
			retErr = errors.Join(retErr, buf.Flush(), f.Close())
			if retErr != nil {
				_ = os.Remove(*details)
			}
		}()
	}
	for _, r := range results {
		a := by[r.Cat]
		if a == nil {
			a = &agg{}
			by[r.Cat] = a
		}
		a.n++
		a.dist += r.Dist
		a.chars += len([]rune(r.Want))
		a.shown += r.Shown
		a.correct += r.Correct
		a.saved += r.Saved
		a.keys += r.Keys
		if r.Dist == 0 {
			a.exact++
		}
		if w != nil {
			if err := w.Encode(r); err != nil {
				return err
			}
		}
	}
	cats := make([]string, 0, len(by))
	for c := range by {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		a := by[c]
		fmt.Printf("%-14s n=%5d 整段正確=%5d（%.2f%%） CER=%.2f%%  Tab 建議=%d 正確=%d 省鍵=%.2f%%\n", c, a.n, a.exact, 100*float64(a.exact)/float64(a.n), 100*float64(a.dist)/float64(a.chars),
			a.shown, a.correct, 100*float64(a.saved)/float64(max(1, a.keys)))
	}
	return nil
}

// 計算 C 實際序列化的各欄位大小（含換行），不輸出任何個人詞面。
func printStats(store []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(store, &fields); err != nil {
		return err
	}
	for _, name := range []string{"Bi", "Ctx", "Uni", "Uses", "BiReadings", "UniReadings", "EvidenceByContext", "EvidenceByWord", "Confirmed", "ZhuyinKeys", "Corrections", "PhraseSeen", "Phrases", "Readings", "Picked", "Tombstones", "Rejects"} {
		raw := fields[name]
		var rows map[string]json.RawMessage
		if err := json.Unmarshal(raw, &rows); err != nil {
			return err
		}
		fmt.Printf("%-18s n=%7d bytes=%9d\n", name, len(rows), len(raw)+1)
	}
	fmt.Printf("%-18s bytes=%9d\n", "user.json", len(store))
	return nil
}
