package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/settings"
)

// #388：引擎 health 的 mode_switch_hint 換成設定的寫法；舊引擎沒回報時不比較。
func TestModeSwitchHintRunningValue(t *testing.T) {
	for _, tc := range []struct{ runtime, want string }{{"false", "off"}, {"true", "on"}, {"", ""}} {
		v, ok := runningValues(map[string]string{"mode_switch_hint": tc.runtime})["mode-switch-hint"]
		if v != tc.want || ok != (tc.runtime != "") {
			t.Fatalf("runtime %q: %q %v", tc.runtime, v, ok)
		}
	}
	if !strings.Contains(setUsage, "set mode-switch-hint on|off（macOS）") {
		t.Fatalf("用法要列出 mode-switch-hint：%s", setUsage)
	}
}

// 只有 macOS 的 settings --json、文字清單列這一項；設定檔裡的值不同於引擎載入的值時標示待套用。
func TestModeSwitchHintContractOnlyOnMac(t *testing.T) {
	base := t.TempDir()
	writeSettings(t, base, `{"mode_switch_hint":false}`)
	r, err := settings.Read(base + "/" + settings.FileName)
	if err != nil {
		t.Fatal(err)
	}
	var text bytes.Buffer
	listSettings(&text, r, r.Path)
	if !settings.ModeSwitchHintSetting(runtime.GOOS) {
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{"mode_switch_hint": "true"}, true))
		for _, it := range doc.Items {
			if it.Key == "mode-switch-hint" {
				t.Fatalf("%s 不該有這一項：%+v", runtime.GOOS, it)
			}
		}
		if strings.Contains(text.String(), "mode-switch-hint") {
			t.Fatalf("%s 的清單不該列這一項：%s", runtime.GOOS, text.String())
		}
		return
	}
	if !strings.Contains(text.String(), "mode-switch-hint=off（") {
		t.Fatalf("清單：%s", text.String())
	}
	for _, running := range []string{"true", "false", ""} {
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{"mode_switch_hint": running}, true))
		it := item(t, doc, "mode-switch-hint")
		if it.Value != "off" || it.Pending != (running == "true") || (it.Running != nil) != (running != "") {
			t.Fatalf("pending contract（引擎 %q）：%+v", running, it)
		}
	}
	if o, err := parseSetArgs([]string{"mode-switch-hint", "off", "-apply", "-json"}); err != nil || len(o.pairs) != 1 || !o.apply {
		t.Fatalf("%+v %v", o, err)
	}
}
