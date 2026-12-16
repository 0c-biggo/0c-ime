// 0c-incremental-cases 凍結逐音節實際 session 候選；答案只寫在評測標籤，不參與召回。
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func main() {
	server := flag.String("server", "", "C 引擎路徑（預設使用 ZC_NATIVE_BIN 或工具同目錄）")
	data := flag.String("data", "", "系統資料包")
	input := flag.String("input", "", "既有開發資料 JSONL")
	output := flag.String("output", "", "新輸出 JSONL")
	partial := flag.Bool("allow-partial", false, "診斷等長前綴候選；不刪掉候選")
	split := flag.String("split", "dev", "資料分割；dev/calibration/test，輸出仍不含模型評分")
	flag.Parse()
	if err := run(*server, *data, *input, *output, *partial, *split); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(server, data, input, output string, partial bool, split string) (retErr error) {
	in, err := os.Open(input)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		retErr = errors.Join(retErr, out.Close())
		if retErr != nil {
			_ = os.Remove(output)
		}
	}()
	eng, err := nativeinput.OpenEvaluator(server, data)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, eng.Close()) }()
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), 1<<20)
	writer := json.NewEncoder(out)
	count := 0
	for scan.Scan() {
		var row struct {
			Publisher string   `json:"publisher"`
			Date      string   `json:"date"`
			Cohort    string   `json:"cohort"`
			ID        string   `json:"case_id"`
			Group     string   `json:"group_id"`
			Split     string   `json:"split"`
			Targets   []string `json:"targets"`
			Query     struct {
				Reading []struct {
					Base   string `json:"base"`
					Tone   int    `json:"tone"`
					Status string `json:"status"`
				} `json:"reading"`
				Dictionary string `json:"dictionary_sha256"`
			} `json:"query"`
		}
		if err = json.Unmarshal(scan.Bytes(), &row); err != nil {
			return err
		}
		if row.Split != split || split != "dev" && split != "calibration" && split != "test" {
			return fmt.Errorf("input partition mismatch")
		}
		if len(row.Targets) != 1 || len([]rune(row.Targets[0])) != len(row.Query.Reading) {
			return fmt.Errorf("unaligned input")
		}
		if err := eng.FreshCapture(partial); err != nil {
			return err
		}
		target := []rune(row.Targets[0])
		reading := []zhuyin.Syllable{}
		for i, item := range row.Query.Reading {
			if item.Status != "complete" || item.Tone < 1 || item.Tone > 5 {
				return fmt.Errorf("unsupported source reading")
			}
			syl := zhuyin.Syllable(item.Base).WithTone(item.Tone)
			reading = append(reading, syl)
			snap, request, err := eng.CaptureSyllable(syl)
			if err != nil {
				return fmt.Errorf("%s 第 %d 音節：%w", row.ID, i+1, err)
			}
			record := map[string]any{"publisher": row.Publisher, "date": row.Date, "cohort": row.Cohort, "case_id": row.ID, "group_id": row.Group, "prefix": i + 1, "target": string(target[:i+1]), "production": snap.Text(), "reading": reading, "dictionary_sha256": row.Query.Dictionary, "request": request}
			if request != nil && (len(request.Candidates) < 2 || request.Candidates[0].Text != snap.Text()) {
				return fmt.Errorf("%s 第 %d 音節：candidate/session mismatch", row.ID, i+1)
			}
			if err = writer.Encode(record); err != nil {
				return err
			}
			count++
		}
	}
	if err = scan.Err(); err != nil {
		return err
	}
	fmt.Printf("Frozen %d prefixes without model scores.\n", count)
	return nil
}
