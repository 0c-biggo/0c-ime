package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestNativeDiagnostics(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行 C 前文診斷")
	}
	dir := t.TempDir()
	lex := "八\tㄅㄚ\t1\n巴\tㄅㄚ\t1\n豆\tㄉㄡˋ\t1\n巴豆\tㄅㄚ ㄉㄡˋ\t1\n" +
		"小\tㄒㄧㄠˇ\t1\n龍\tㄌㄨㄥˊ\t1\n小龍\tㄒㄧㄠˇ ㄌㄨㄥˊ\t1\n" +
		"小籠包\tㄒㄧㄠˇ ㄌㄨㄥˊ ㄅㄠ\t1\n小籠包\tㄒㄧㄠˇ ㄌㄨㄥˊ ㄅㄠˇ\t0.5\n小籠湯包\tㄒㄧㄠˇ ㄌㄨㄥˊ ㄊㄤ ㄅㄠ\t1\n"
	lm := "八\t0.02\n巴\t0.001\n豆\t0.003\n巴豆\t0.1\n小\t0.001\n龍\t0.001\n小龍\t0.001\n小籠包\t0.25\n小籠湯包\t0.125\n"
	for name, s := range map[string]string{"lexicon.tsv": lex, "lm.tsv": lm} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e, err := nativeinput.OpenEvaluator("", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	}()
	type explanation struct {
		Reachable bool
		Score     float64 `json:"log_score"`
		Segments  []struct {
			Word          string
			Partial       bool
			Contributions []struct {
				Word               string
				Reading            []string
				Mass, Continuation float64
			}
		}
	}
	parse := func(raw json.RawMessage) explanation {
		t.Helper()
		var path explanation
		if err := json.Unmarshal(raw, &path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// 左文只排單字，加入右文後可由「巴豆」整詞勝出，手選「巴」也能包在詞內。
	ys := zhuyin.ParseReading("ㄅㄚ ㄉㄡˋ")
	r, err := e.Diagnose(ys, 0, 1, "巴", true)
	if err != nil {
		t.Fatal(err)
	}
	if r.LeftOnlyRank != 2 || r.ContextRank != 1 || strings.Join(r.ContextTop5, "") != "巴八" ||
		strings.Join(r.Forced, "") != "巴豆" || r.TargetScoreDelta == nil || *r.TargetScoreDelta != 0 {
		t.Fatal(r)
	}
	if p := parse(r.TargetPath); !p.Reachable || len(p.Segments) != 1 || p.Segments[0].Word != "巴豆" {
		t.Fatal(p)
	}
	// 句尾合計兩個長詞。相同詞的其他後續讀音不重複加分，前綴也不能當成已鎖定的完整詞。
	r, err = e.Diagnose(zhuyin.ParseReading("ㄒㄧㄠˇ ㄌㄨㄥˊ"), 0, 2, "小籠", true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.HasHomophone || r.HomophoneBest != "小籠包" || math.Abs(r.HomophoneConf-2.0/3) > 1e-12 ||
		len(r.Forced) != 0 || r.TargetScoreDelta != nil || parse(r.TargetPath).Reachable ||
		strings.Join(r.Unbounded, "") != "小龍" {
		t.Fatal(r)
	}
	p := parse(r.BestPath)
	if !p.Reachable || len(p.Segments) != 1 || !p.Segments[0].Partial || p.Segments[0].Word != "小籠" {
		t.Fatal(p)
	}
	c := p.Segments[0].Contributions
	if len(c) != 2 || c[0].Word != "小籠包" || strings.Join(c[0].Reading, " ") != "ㄒㄧㄠˇ ㄌㄨㄥˊ ㄅㄠ" ||
		c[1].Word != "小籠湯包" || c[0].Continuation != 0.5 || c[1].Continuation != 0.5 ||
		math.Abs(c[0].Mass+c[1].Mass-math.Exp(p.Score)) > 1e-12 {
		t.Fatal(c)
	}
	if p := parse(r.WithoutPrefix); len(p.Segments) != 1 || p.Segments[0].Word != "小龍" {
		t.Fatal(p)
	}
	r, err = e.Diagnose(ys, 0, 1, "八", false)
	if err != nil || len(r.BestPath) != 0 || r.ContextRank != 2 || r.TargetScoreDelta == nil || *r.TargetScoreDelta >= 0 {
		t.Fatal(r, err)
	}
}
