package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestSingleGatePages(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行單字候選測試")
	}
	dir := t.TempDir()
	var lex, lm string
	var want []string
	for i, r := range []rune("一衣伊醫依壹漪猗揖噫翳禕咿") {
		lex += fmt.Sprintf("%c\tㄧ\t1\n", r)
		lm += fmt.Sprintf("%c\t%.4f\n", r, 0.04/float64(i+1))
		want = append(want, string(r))
	}
	want = append(want, "ㄧ") // 最後一項是原樣注音
	for name, s := range map[string]string{"lexicon.tsv": lex, "lm.tsv": lm} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	visit := func(e *nativeinput.Evaluator, i int) ([]int, error) {
		if text := e.Type([]zhuyin.Syllable{"ㄧ"}).Text(); text != "一" {
			return nil, fmt.Errorf("第 %d 筆殘留組字 %q", i, text)
		}
		list := e.Do(proto.Request{Type: proto.Candidates, Length: 1}).Candidates
		if list == nil || list.Pages != 2 {
			return nil, fmt.Errorf("缺少第二頁 %+v", list)
		}
		items, err := pages(e, list)
		if err != nil {
			return nil, err
		}
		if !slices.Equal(items, want) {
			return nil, fmt.Errorf("候選順序 %v", items)
		}
		return []int{i}, nil
	}
	jobs := []int{3, 9, 1, 2, 8}
	for _, n := range []int{0, 2} {
		got, err := nativeinput.Evaluate("", dir, n, jobs, nil, visit)
		if err != nil || !slices.Equal(got, jobs) {
			t.Fatalf("工作行程 %d 得到 %v %v", n, got, err)
		}
	}
	if got, err := nativeinput.Evaluate(filepath.Join(dir, "missing"), dir, 2, jobs, nil, visit); err == nil || got != nil {
		t.Fatalf("引擎失敗仍產生結果 %v %v", got, err)
	}
}
