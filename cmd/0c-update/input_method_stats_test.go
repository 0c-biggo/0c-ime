package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInputMethodStats(t *testing.T) {
	base := t.TempDir()
	if inputMethodStats(base) != nil {
		t.Fatal("no file: nothing attached")
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(base, inputMethodStatsFile), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"schema":1,"pid":42,"version":"0.2.10","started_at":"2026-11-06T09:00:00Z","written_at":"2026-11-06T09:10:00Z",
		"activations":3,"deactivations":2,"keys":21,"activations_since_wake":1,"keys_since_wake":0,
		"last_activate_at":"2026-11-06T09:05:00Z","last_wake_at":"2026-11-06T09:04:00Z",
		"floating":{"rescues":1,"fields":1,"apps":{"com.google.Chrome":2}},"typed":"不該出現"}`)
	got := inputMethodStats(base)
	if got == nil || got["keys"] != 21 || got["keys_since_wake"] != 0 || got["last_wake_at"] != "2026-11-06T09:04:00Z" || got["version"] != "0.2.10" {
		t.Fatalf("stats: %#v", got)
	}
	if _, ok := got["last_key_at"]; ok {
		t.Fatal("missing times stay missing")
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "不該出現") || !strings.Contains(string(b), `"apps":{"com.google.Chrome":2}`) {
		t.Fatalf("only known fields are copied: %s", b)
	}
	if _, ok := got["secure_input"]; ok {
		t.Fatal("older shells have no secure_input")
	}
	write(`{"schema":1,"keys":1,"secure_input":{"stuck":2,"warnings":1,"last_stuck_at":"2026-11-24T09:00:00Z","app":"不該出現"}}`)
	got = inputMethodStats(base)
	secure, _ := got["secure_input"].(map[string]any)
	if secure == nil || secure["stuck"] != 2 || secure["warnings"] != 1 || secure["last_stuck_at"] != "2026-11-24T09:00:00Z" {
		t.Fatalf("secure input: %#v", got["secure_input"])
	}
	if _, ok := secure["last_released_at"]; ok {
		t.Fatal("missing release time stays missing")
	}
	if _, ok := secure["notices"]; ok {
		t.Fatal("older shells have no notices")
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "不該出現") {
		t.Fatalf("only known secure input fields are copied: %s", b)
	}
	write(`{"schema":1,"keys":1,"secure_input":{"stuck":0,"warnings":0,"notices":3,"last_notice_at":"2026-12-01T10:00:00Z"}}`)
	secure, _ = inputMethodStats(base)["secure_input"].(map[string]any)
	if secure["notices"] != 3 || secure["last_notice_at"] != "2026-12-01T10:00:00Z" {
		t.Fatalf("secure input notices: %#v", secure)
	}
	if _, ok := got["main_thread_stalls"]; ok {
		t.Fatal("older shells have no main_thread_stalls")
	}
	// #391：主執行緒停頓的次數、最長、來源與最近一次照抄，來源名稱太長的不抄。
	write(`{"schema":1,"keys":1,"main_thread_stalls":{"count":3,"longest_ms":2500,"sources":{"key":2,"menu":1,"` + strings.Repeat("x", 40) + `":1},"last_at":"2026-12-01T10:00:00Z","last_source":"menu","text":"不該出現"}}`)
	got = inputMethodStats(base)
	stalls, _ := got["main_thread_stalls"].(map[string]any)
	sources, _ := stalls["sources"].(map[string]int)
	if stalls == nil || stalls["count"] != 3 || stalls["longest_ms"] != 2500 || stalls["last_at"] != "2026-12-01T10:00:00Z" ||
		stalls["last_source"] != "menu" || len(sources) != 2 || sources["key"] != 2 || sources["menu"] != 1 {
		t.Fatalf("main thread stalls: %#v", got["main_thread_stalls"])
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "不該出現") {
		t.Fatalf("only known stall fields are copied: %s", b)
	}
	write(`{"schema":1,"keys":1,"main_thread_stalls":{"count":0,"longest_ms":0,"sources":{}}}`)
	if stalls, _ := inputMethodStats(base)["main_thread_stalls"].(map[string]any); stalls == nil || stalls["count"] != 0 {
		t.Fatalf("no stalls yet: %#v", stalls)
	} else if _, ok := stalls["last_at"]; ok {
		t.Fatal("missing stall time stays missing")
	}
	write(`{"schema":2,"keys":1}`)
	if inputMethodStats(base) != nil {
		t.Fatal("unknown schema is not attached")
	}
	write(`{"schema":1,`)
	if inputMethodStats(base) != nil {
		t.Fatal("broken file is not attached")
	}
	write(`{"schema":1,"pad":"` + strings.Repeat("x", inputMethodStatsLimit) + `"}`)
	if inputMethodStats(base) != nil {
		t.Fatal("oversized file is not attached")
	}
}
