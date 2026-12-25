//go:build zigen && !windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/update"
)

// 兩套一起裝在同一台 Mac：靈犀字根的更新器只碰自己的行程、路徑與收據。
func TestZigenMacIgnoresZhuyin(t *testing.T) {
	const im = "/Users/a/Library/Input Methods/"
	ps := " 10 " + im + "0c.app/Contents/MacOS/0c\n 11 " + im + "Zuin.app/Contents/MacOS/Zuin\n 12 " + im + "0c-zigen.app/Contents/MacOS/0c-zigen\n" +
		" 13 " + im + "0c-zigen.app/Contents/MacOS/0c-zigen-server\n 14 /tmp/0c-zigen\n"
	got := macShellProcesses(ps)
	if len(got) != 1 || got[0].PID != "12" || got[0].App != im+"0c-zigen.app" {
		t.Fatalf("外殼行程：%+v", got)
	}
	for _, p := range macOwnedPaths {
		if !strings.Contains(p, "zigen") {
			t.Errorf("修復擁有者會動到 %s", p)
		}
	}
	for _, app := range []string{"", "Zuin.app", "0c.app"} {
		file := filepath.Join(t.TempDir(), "receipt.json")
		os.WriteFile(file, []byte(`{"app":"`+app+`","active":true,"files":{}}`), 0o600)
		if _, err := readMacSettingsReceipt(file); err == nil {
			t.Errorf("接受了 App 是 %q 的收據", app)
		}
	}
}

// 靈犀字根有自己的版本號：靈犀注音「從某一版起才有」的功能，第一版就有，也沒有它的舊版要處理。
func TestZigenMacVersionGates(t *testing.T) {
	no := false
	parentOnly := inputSourceHealth{Sources: []inputSourceState{{Present: true, Listed: new(bool)}, {Present: true, Listed: &no}}}
	*parentOnly.Sources[0].Listed = true
	for _, v := range []string{"0.1.0-dev.1", "0.1.0", "0.2.8", "1.0.0"} {
		if !inspectInputSourceSupported(v) || !queryInputSourceSupported(v) {
			t.Errorf("%s 被當成沒有查詢參數", v)
		}
		if order, err := update.CompareVersion(v, selftestSince); err != nil || order < 0 {
			t.Errorf("%s 會略過自我測試", v)
		}
		if legacyModeMissing(v, parentOnly) {
			t.Errorf("%s 被當成要補模式的舊版", v)
		}
		if macKeepsRightShift(&update.MacReceipt{Version: v}, true) {
			t.Errorf("從 %s 更新時改了中英切換鍵", v)
		}
	}
	if macKeepsRightShift(nil, true) {
		t.Error("收據遺失時改了中英切換鍵")
	}
}

// 第一次安裝只登記：還沒加入倉頡、速成是正常的，不重新登記、不重啟選單，也不留待登入後補做。
func TestZigenMacAwaitingChoice(t *testing.T) {
	h, err := parseInputSourceHealth([]byte(`{"awaiting_choice":true,"sources":[` +
		`{"id":"com.biggo.inputmethod.zigen","present":true,"enabled":false,"listed":false,"select_capable":false,"selected":false},` +
		`{"id":"com.biggo.inputmethod.zigen.Cangjie","present":true,"enabled":false,"listed":false,"select_capable":true,"selected":false}]}`))
	if err != nil || h.problem() != "" {
		t.Fatalf("%v：%q", err, h.problem())
	}
	outcome, steps := inputSourceRepair{inspect: func() (inputSourceHealth, error) { return h, nil }, wait: func(time.Duration) {}}.run(nil)
	if outcome != "ok" || len(steps) != 1 {
		t.Fatalf("%s %+v", outcome, steps)
	}
	h.Sources[1].Present = false
	if h.problem() != "com.biggo.inputmethod.zigen.Cangjie missing" {
		t.Fatalf("登記不見了沒有回報：%q", h.problem())
	}
	h.AwaitingChoice, h.Sources[1].Present = false, true
	if h.problem() == "" {
		t.Fatal("加入過之後不在清單裡沒有回報")
	}
}

func TestZigenMacInstallNote(t *testing.T) {
	for _, tc := range []struct {
		added map[string]bool
		err   error
		want  string
	}{
		{map[string]bool{"cangjie": false, "quick": false}, nil, "加入「靈犀倉頡」或「靈犀速成」。"},
		{nil, errors.New("讀不到"), "加入「靈犀倉頡」或「靈犀速成」。"},
		{map[string]bool{"cangjie": false, "quick": true}, nil, "已加入的輸入方式：「靈犀速成」。"},
		{map[string]bool{"cangjie": true, "quick": true}, nil, "已加入的輸入方式：「靈犀倉頡」、「靈犀速成」。"},
	} {
		if got := inputSourceNote(func() (map[string]bool, error) { return tc.added, tc.err }); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%v %v：%s", tc.added, tc.err, got)
		}
	}
}
