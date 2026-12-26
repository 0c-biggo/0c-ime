package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateResidentEngine() func() {
	// 有些案例在 t.Setenv 之前就會查更新狀態。先隔離整個程序，
	// 但讓需要 go build 的案例沿用原本的模組與編譯快取。
	for _, key := range []string{"GOMODCACHE", "GOCACHE"} {
		if value, err := exec.Command("go", "env", key).Output(); err == nil {
			if err := os.Setenv(key, strings.TrimSpace(string(value))); err != nil {
				panic(err)
			}
		}
	}
	home, err := os.MkdirTemp("", "0c-update-home-")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("HOME", home); err != nil {
		os.RemoveAll(home)
		panic(err)
	}
	// 每個案例有自己的 HOME，不可沿用第一個案例已快取的個人目錄。
	savedSupport := supportDir
	supportDir = resolveMacSupport
	spawnResident = func() error { return nil }
	adoptSchedule = func(bool) {} // 不改這台機器的背景項目登記與備份（#205）
	// 安裝、回復與排程的測試不結束、不啟動這台機器上的輸入法程式，也不看這台機器有沒有鎖定。
	list, observe, away, launch := listMacShells, observeMacShells, userAway, launchMacShell
	listMacShells = func(string) []uiProcess { return nil }
	observeMacShells = func(string) ([]uiProcess, error) { return nil, nil }
	userAway = func() bool { return false }
	launchMacShell = func(string) {}
	cacheDir := userCacheDir
	userCacheDir = func() string { return "" } // 不刪這台機器的系統快取
	helper, probe := stuckShellHelper, probeMacShell
	stuckShellHelper = func(string) string { return "" } // 不問、不結束這台機器上的輸入法程式（#393）
	probeMacShell = func(string) shellProbe { return probeUnknown }
	checkInputSource := checkInputSourceAfterHandover
	checkInputSourceAfterHandover = func(string) {} // 不查、不重新登記這台機器的輸入來源（#351）
	followUp, spawnFollowUp := followUpInputSource, spawnInputSourceFollowUp
	followUpInputSource = func(string, string, string, time.Duration) bool { return false } // 不起補做的背景程式（#348）
	spawnInputSourceFollowUp = func() {}
	legacyMode := completeLegacyInputMode
	completeLegacyInputMode = func(string) {} // 不對這台機器的輸入來源送要求（#348）
	state, relogin, retire, spawn, kick, printAgent := agentScheduleState, agentReloginRequired, retireForAdoption, spawnAdopt, kickAgent, launchctlPrintAgent
	agentScheduleState = func(string, string) (string, error) { return "", fmt.Errorf("isolated agent state") }
	agentReloginRequired = func(string) bool { return true }
	retireForAdoption = func(string) bool { return false }
	spawnAdopt, kickAgent = func() {}, func() {}
	launchctlPrintAgent = func() (string, error) { return "", fmt.Errorf("isolated launchctl") }
	return func() {
		os.RemoveAll(home)
		supportDir = savedSupport
		listMacShells, observeMacShells, userAway, launchMacShell = list, observe, away, launch
		userCacheDir = cacheDir
		stuckShellHelper, probeMacShell = helper, probe
		checkInputSourceAfterHandover = checkInputSource
		followUpInputSource, spawnInputSourceFollowUp = followUp, spawnFollowUp
		completeLegacyInputMode = legacyMode
		agentScheduleState, agentReloginRequired, retireForAdoption, spawnAdopt, kickAgent, launchctlPrintAgent = state, relogin, retire, spawn, kick, printAgent
	}
}

func TestMacSupportFollowsTestHome(t *testing.T) {
	for range 2 {
		home := t.TempDir()
		t.Setenv("HOME", home)
		if got, want := basePath(), filepath.Join(home, "Library/Application Support/0c"); got != want {
			t.Fatalf("使用了其他 HOME 的設定目錄 %q，預期 %q", got, want)
		}
	}
}
