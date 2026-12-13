package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/releasenotes"
)

// notesLint 檢查公開摘要（#410）：設定程式的更新頁依項目開頭的平台前綴，只列所有系統與自己系統的項目。前綴只是
// 寫作慣例，所以發布前用設定程式那一份規則（internal/releasenotes）檢查一次：開頭像平台前綴、卻不是認得的寫法，
// 或超過設定程式顯示上限的項目，在這裡擋下。
//
// 輸入是 JSON：官網清單（有 changelog 的物件），或 [{"version","items":[…]}] 的陣列（scripts/site_manifest.py 的
// parse_changelog 結果，可以另外帶一筆 version 為「未發布」的）。預設讀標準輸入。
func notesLint(args []string, stdin io.Reader) error {
	flags := flag.NewFlagSet("notes-lint", flag.ContinueOnError)
	file := flags.String("file", "", "要檢查的 JSON 檔；預設讀標準輸入")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("不接受額外位置參數")
	}
	input := stdin
	if *file != "" {
		f, err := os.Open(*file)
		if err != nil {
			return err
		}
		defer f.Close()
		input = f
	}
	b, err := io.ReadAll(input)
	if err != nil {
		return err
	}
	entries, err := lintEntries(b)
	if err != nil {
		return err
	}
	problems := releasenotes.Lint(entries)
	if len(problems) == 0 {
		return nil
	}
	lines := make([]string, len(problems))
	for i, p := range problems {
		lines[i] = "  " + p.String()
	}
	return fmt.Errorf("公開摘要有 %d 個項目要改（設定程式更新頁依平台前綴分組，見 CONTRIBUTING.md）：\n%s", len(problems), strings.Join(lines, "\n"))
}

func lintEntries(b []byte) ([]releasenotes.Entry, error) {
	var entries []releasenotes.Entry
	if err := json.Unmarshal(b, &entries); err == nil {
		return entries, nil
	}
	var manifest struct {
		Changelog *[]releasenotes.Entry `json:"changelog"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil || manifest.Changelog == nil {
		return nil, fmt.Errorf("輸入不是公開摘要的 JSON（官網清單，或 [{version, items}] 的陣列）")
	}
	return *manifest.Changelog, nil
}
