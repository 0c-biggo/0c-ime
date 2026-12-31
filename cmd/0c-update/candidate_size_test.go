package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/settings"
)

// #396：引擎 health 的 candidate_size 就是設定的寫法；舊引擎沒回報時不比較。
func TestCandidateSizeRunningValue(t *testing.T) {
	for _, v := range []string{"standard", "large", "extra-large", ""} {
		got, ok := runningValues(map[string]string{"candidate_size": v})["candidate-size"]
		if got != v || ok != (v != "") {
			t.Fatalf("runtime %q：%q %v", v, got, ok)
		}
	}
	if !strings.Contains(setUsage, "set candidate-size standard|large|extra-large（macOS、Windows）") {
		t.Fatalf("用法要列出 candidate-size：%s", setUsage)
	}
}

// #474：同上，引擎的 candidate_rows 就是設定的寫法。
func TestCandidateRowsRunningValue(t *testing.T) {
	if got := runningValues(map[string]string{"candidate_rows": "6"})["candidate-rows"]; got != "6" {
		t.Fatalf("執行中的值：%q", got)
	}
	if _, ok := runningValues(nil)["candidate-rows"]; ok || !strings.Contains(setUsage, "set candidate-rows 2|4|6（macOS、Windows）") {
		t.Fatalf("舊引擎不比較，用法要列出：%s", setUsage)
	}
}

// 只有 macOS、Windows 的 settings --json、文字清單列這一項；設定檔裡的值不同於引擎載入的值時標示待套用。
func TestCandidateSizeContractOnlyOnMacAndWindows(t *testing.T) {
	base := t.TempDir()
	writeSettings(t, base, `{"candidate_size":"extra-large"}`)
	r, err := settings.Read(base + "/" + settings.FileName)
	if err != nil {
		t.Fatal(err)
	}
	var text bytes.Buffer
	listSettings(&text, r, r.Path)
	if !settings.CandidateSizeSetting(runtime.GOOS) {
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{"candidate_size": "standard"}, true))
		for _, it := range doc.Items {
			if it.Key == "candidate-size" {
				t.Fatalf("%s 不該有這一項：%+v", runtime.GOOS, it)
			}
		}
		if strings.Contains(text.String(), "candidate-size") {
			t.Fatalf("%s 的清單不該列這一項：%s", runtime.GOOS, text.String())
		}
		return
	}
	if !strings.Contains(text.String(), "candidate-size=extra-large（") {
		t.Fatalf("清單：%s", text.String())
	}
	for _, running := range []string{"standard", "extra-large", ""} {
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{"candidate_size": running}, true))
		it := item(t, doc, "candidate-size")
		if it.Value != "extra-large" || it.Pending != (running == "standard") || (it.Running != nil) != (running != "") {
			t.Fatalf("pending contract（引擎 %q）：%+v", running, it)
		}
	}
	if o, err := parseSetArgs([]string{"candidate-size", "large", "-apply", "-json"}); err != nil || len(o.pairs) != 1 || !o.apply {
		t.Fatalf("%+v %v", o, err)
	}
}
