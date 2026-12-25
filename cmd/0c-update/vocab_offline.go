package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/product"
)

// 引擎未常駐時，啟動 C 服務的一次性詞彙模式。由持有 engine.lock 的子行程
// 讀寫 vocab.json，不讀 user.json，也不啟動模型、IPC 或 API。
var errEngineBusy = errors.New("另一個引擎正在使用個人資料")

// offlineVocabOp：不需要引擎狀態、可以只靠 vocab.json 與資料包回答的指令。
func offlineVocabOp(op string) bool {
	switch op {
	case proto.VocabLearned, proto.VocabKeep, proto.VocabForget, proto.VocabUnlearn, proto.VocabForgotten,
		proto.VocabRelearn, proto.VocabLearnedUndo:
		return false // 要讀寫學習資料，只能交給引擎
	}
	return true
}

// vocabOffline 只在子行程取得寫入鎖之前回報忙碌時允許轉送。
// 逾時或無法解析回覆時，檔案可能已寫回，不能重送修改。
func vocabOffline(base string, req proto.VocabRequest) (proto.VocabResponse, error) {
	var empty proto.VocabResponse
	if !offlineVocabOp(req.Op) {
		return empty, errors.New("引擎沒有在執行，學到的詞要在輸入法執行時才能管理；切換到" + product.Name + "打一個字後再試")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return empty, err
	}
	server, data := offlineEngine(base)
	if server == "" {
		return empty, errors.New("找不到已安裝的 " + product.ID + "-server，無法離線管理自訂詞彙")
	}
	args := []string{"-vocab-offline", filepath.Join(base, "user.json")}
	if needsLexicon(req.Op) && data != "" {
		args = append(args, data)
	}
	// 空陣列表示原本沒有讀音。VocabRequest 的 omitempty 會把它當成不檢查。
	var expect *[]string
	if req.Expect != nil {
		expect = &req.Expect
	}
	raw, err := json.Marshal(struct {
		proto.VocabRequest
		Expect *[]string `json:"expect,omitempty"`
	}{req, expect})
	if err != nil {
		return empty, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), vocabRequestTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, server, args...)
	hideWindow(cmd)
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if exit.ExitCode() == 20 { // cmd/0c-server/native/offline.c
				return empty, errEngineBusy
			}
			if msg := strings.TrimSpace(string(exit.Stderr)); msg != "" {
				return empty, errors.New(msg)
			}
		}
		return empty, fmt.Errorf("離線詞彙指令失敗：%w", err)
	}
	var reply struct {
		Vocab *proto.VocabResponse `json:"vocab"`
	}
	if json.Unmarshal(out, &reply) != nil || reply.Vocab == nil || (!reply.Vocab.OK && reply.Vocab.Error == nil) {
		return empty, errors.New("離線詞彙指令回覆格式錯誤")
	}
	return *reply.Vocab, nil
}

func needsLexicon(op string) bool { return op == proto.VocabAnnotate || op == proto.VocabRank }

// models 與離線詞彙指令要使用同一份字典。
func dataPackDir(base string) string {
	_, data := offlineEngine(base)
	if data != "" {
		if _, err := os.Stat(filepath.Join(data, "manifest.json")); err == nil {
			return data
		}
	}
	return ""
}
