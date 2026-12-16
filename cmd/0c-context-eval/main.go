// 0c-context-eval 重播人工固定注音的上下文案例；不讀個人資料、不改參考輸入。
package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (err error) {
	data := flag.String("data", "build/data", "編譯資料包")
	cases := flag.String("cases", "testdata/cases/context_cases.tsv", "人工固定注音的案例")
	explain := flag.Bool("explain", false, "列出首選與目標鎖定路徑的語言／讀音／前綴分數")
	server := flag.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	sequences := flag.String("sequences", "", "重播更正操作案例 JSON（按詞面選取，不依候選序號；不讀寫個人檔）")
	flag.Parse()
	if *sequences != "" {
		return runSequences(*server, *data, *sequences)
	}
	f, err := os.Open(*cases)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("缺少案例標題列")
	}
	session, err := nativeinput.OpenEvaluator(*server, *data)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, session.Close()) }()
	provenance := eval.NativeProvenance(*data, session.ServerPath())
	for _, row := range rows[1:] {
		if len(row) != 7 {
			return fmt.Errorf("案例需要七欄：%v", row)
		}
		start, err := strconv.Atoi(row[3])
		if err != nil {
			return err
		}
		length, err := strconv.Atoi(row[4])
		if err != nil {
			return err
		}
		syls := zhuyin.ParseReading(row[2])
		if start < 0 || length <= 0 || start > len(syls)-length || len([]rune(row[5])) != length {
			return fmt.Errorf("%s: 目標區間或字數不合法", row[0])
		}
		session.Do(proto.Request{Type: proto.Cancel})
		session.Do(proto.Request{Type: proto.Pause, On: true})
		var snap proto.Snapshot
		keys, rewrites := 0, 0
		previous := []rune{}
		var rewriteStats eval.RewriteStats
		for syllableIndex, syl := range syls {
			if !syl.Legal() {
				return fmt.Errorf("%s: 非法注音 %s", row[0], syl)
			}
			for _, k := range layout.Standard.Keys(syl) {
				snap = session.Do(proto.Request{Type: proto.Key, Key: string(k)})
				keys++
			}
			cur := []rune(snap.Text())
			rewriteStats.Observe(string(previous), string(cur), row[1], syllableIndex+1)
			for i := 0; i < len(previous) && i < len(cur); i++ {
				if previous[i] != cur[i] {
					rewrites++
				}
			}
			previous = cur
		}
		shown, suggestion := snap.Text(), snap.Suggestion
		diag, err := session.Diagnose(syls, start, length, row[5], *explain)
		if err != nil {
			return fmt.Errorf("%s: %w", row[0], err)
		}
		accepted := ""
		preview := ""
		tabKeys := 0
		if row[6] != "" {
			after := session.Do(proto.Request{Type: proto.Key, Key: proto.KeyTab})
			if after.Handled {
				tabKeys++
				if after.SuggestionEdit != nil {
					preview = after.Suggestion
					after = session.Do(proto.Request{Type: proto.Key, Key: proto.KeyTab})
					tabKeys++
				}
				accepted = after.Text()
			}
		}
		// 手動修正以真正的方向鍵／候選反白／Enter 重播，不把 cursor API 當一鍵。
		manualKeys, corrected := 0, ""
		if row[6] == "" && shown != row[1] {
			for range len(syls) - start {
				snap = session.Do(proto.Request{Type: proto.Key, Key: proto.KeyLeft})
				manualKeys++
			}
			snap = session.Do(proto.Request{Type: proto.Key, Key: proto.KeyDown})
			manualKeys++
			// 候選內 Tab 切換詞長；避免為了兩字詞走過整份單字清單。
			for attempts := 0; snap.Candidates != nil && snap.Candidates.Length != length && attempts < 8; attempts++ {
				snap = session.Do(proto.Request{Type: proto.Key, Key: proto.KeyTab})
				manualKeys++
			}
			seen := map[string]bool{}
			for snap.Candidates != nil {
				c := snap.Candidates
				state := fmt.Sprintf("%d/%d/%d", c.Length, c.Page, c.Highlight)
				if seen[state] {
					break
				}
				seen[state] = true
				if c.Items[c.Highlight].Text == row[5] {
					snap = session.Do(proto.Request{Type: proto.Key, Key: proto.KeyEnter})
					manualKeys++
					corrected = snap.Text()
					break
				}
				snap = session.Do(proto.Request{Type: proto.Key, Key: proto.KeyDown})
				manualKeys++
			}
		}
		result := map[string]any{
			"runtime": provenance, "personal_loaded": false, "rewrite_stats": rewriteStats,
			"id": row[0], "want": row[1], "reading": row[2], "shown": shown, "whole_correct": shown == row[1],
			"typing_keys": keys, "rewritten_characters": rewrites, "target": row[5],
			"left_only_rank": diag.LeftOnlyRank, "context_rank": diag.ContextRank, "context_top5": diag.ContextTop5, "candidate_us": diag.TimesUS[0],
			"suggestion": suggestion, "accepted": accepted, "expected_completion": row[6],
			"homophone_best": diag.HomophoneBest, "homophone_conf": diag.HomophoneConf, "has_homophone": diag.HasHomophone,
			"requested_preview": preview, "tab_keys": tabKeys,
			"candidate_p95_us_30": diag.TimesUS[29], "candidate_p99_us_30": diag.TimesUS[30],
			"forced_target_text": strings.Join(diag.Forced, ""), "target_score_delta": diag.TargetScoreDelta,
			"unbounded_decode":                        strings.Join(diag.Unbounded, ""),
			"manual_correction_keys_excluding_commit": manualKeys, "corrected_text": corrected,
		}
		if *explain {
			result["best_path"] = diag.BestPath
			result["target_path"] = diag.TargetPath
			result["without_prefix"] = diag.WithoutPrefix
		}
		if err := session.Err(); err != nil {
			return fmt.Errorf("%s: %w", row[0], err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			return err
		}
	}
	return nil
}
