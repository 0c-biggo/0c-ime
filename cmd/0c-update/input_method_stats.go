package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// macOS 輸入法外殼的診斷計數（#266）：外殼寫在個人資料目錄的 input-method-stats.json（platforms/macos/Sources/ShellStats.swift），
// 匯出狀態時附在 shell.input_method_stats。只有次數、時間與浮動組字（#84）用在哪些 App 的 bundle ID，沒有按鍵或文字內容。
// secure_input 是安全輸入被背景程式卡住的次數、提醒過幾次與最近的時間（#349），以及終端機裡提示過幾次安全輸入開啟中
// （notices，不是按鍵數），不記是哪個程式；舊外殼沒有這一項。
// main_thread_stalls 是主執行緒上一段工作做了 0.3 秒以上的次數、最長幾毫秒、各來源（key、menu 等固定名稱）的次數與最近一次（#391）；
// 舊外殼沒有這一項。
// 只照抄認得的欄位，檔案太大、壞掉或不存在時不附。
const (
	inputMethodStatsFile  = "input-method-stats.json"
	inputMethodStatsLimit = 64 << 10
	inputMethodStatsApps  = 20
)

func inputMethodStats(base string) map[string]any {
	f, err := os.Open(filepath.Join(base, inputMethodStatsFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, inputMethodStatsLimit+1))
	if err != nil || len(data) > inputMethodStatsLimit {
		return nil
	}
	var raw struct {
		Schema               int    `json:"schema"`
		PID                  int    `json:"pid"`
		Version              string `json:"version"`
		StartedAt            string `json:"started_at"`
		WrittenAt            string `json:"written_at"`
		Activations          int    `json:"activations"`
		Deactivations        int    `json:"deactivations"`
		Keys                 int    `json:"keys"`
		ActivationsSinceWake int    `json:"activations_since_wake"`
		KeysSinceWake        int    `json:"keys_since_wake"`
		LastActivateAt       string `json:"last_activate_at"`
		LastKeyAt            string `json:"last_key_at"`
		LastWakeAt           string `json:"last_wake_at"`
		LastSleepAt          string `json:"last_sleep_at"`
		Floating             struct {
			Rescues int            `json:"rescues"`
			Fields  int            `json:"fields"`
			Apps    map[string]int `json:"apps"`
		} `json:"floating"`
		SecureInput *struct {
			Stuck          int    `json:"stuck"`
			Warnings       int    `json:"warnings"`
			LastStuckAt    string `json:"last_stuck_at"`
			LastReleasedAt string `json:"last_released_at"`
			Notices        int    `json:"notices"`
			LastNoticeAt   string `json:"last_notice_at"`
		} `json:"secure_input"`
		MainThreadStalls *struct {
			Count      int            `json:"count"`
			LongestMs  int            `json:"longest_ms"`
			Sources    map[string]int `json:"sources"`
			LastAt     string         `json:"last_at"`
			LastSource string         `json:"last_source"`
		} `json:"main_thread_stalls"`
	}
	if json.Unmarshal(data, &raw) != nil || raw.Schema != 1 {
		return nil
	}
	out := map[string]any{
		"pid": raw.PID, "started_at": raw.StartedAt, "written_at": raw.WrittenAt,
		"activations": raw.Activations, "deactivations": raw.Deactivations, "keys": raw.Keys,
		"activations_since_wake": raw.ActivationsSinceWake, "keys_since_wake": raw.KeysSinceWake,
	}
	for key, value := range map[string]string{"version": raw.Version, "last_activate_at": raw.LastActivateAt,
		"last_key_at": raw.LastKeyAt, "last_wake_at": raw.LastWakeAt, "last_sleep_at": raw.LastSleepAt} {
		if value != "" {
			out[key] = value
		}
	}
	apps := map[string]int{}
	for id, n := range raw.Floating.Apps {
		if len(apps) == inputMethodStatsApps {
			break
		}
		if len(id) <= 128 {
			apps[id] = n
		}
	}
	out["floating"] = map[string]any{"rescues": raw.Floating.Rescues, "fields": raw.Floating.Fields, "apps": apps}
	if s := raw.SecureInput; s != nil {
		secure := map[string]any{"stuck": s.Stuck, "warnings": s.Warnings}
		if s.Notices > 0 {
			secure["notices"] = s.Notices
		}
		for key, value := range map[string]string{"last_stuck_at": s.LastStuckAt, "last_released_at": s.LastReleasedAt,
			"last_notice_at": s.LastNoticeAt} {
			if value != "" {
				secure[key] = value
			}
		}
		out["secure_input"] = secure
	}
	if m := raw.MainThreadStalls; m != nil {
		sources := map[string]int{}
		for id, n := range m.Sources {
			if len(sources) == inputMethodStatsApps {
				break
			}
			if len(id) <= 32 {
				sources[id] = n
			}
		}
		stalls := map[string]any{"count": m.Count, "longest_ms": m.LongestMs, "sources": sources}
		if m.LastAt != "" {
			stalls["last_at"] = m.LastAt
		}
		if m.LastSource != "" && len(m.LastSource) <= 32 {
			stalls["last_source"] = m.LastSource
		}
		out["main_thread_stalls"] = stalls
	}
	return out
}
