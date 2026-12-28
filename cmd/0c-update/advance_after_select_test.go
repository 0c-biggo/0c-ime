package main

import (
	"testing"

	"github.com/0c-biggo/0c-ime/internal/settings"
)

// #133：「選字後游標移到下一個字」經 settings --json 給設定程式；引擎載入的值不同時標示待套用。
func TestAdvanceAfterSelectContractReportsPendingAndUnknownRuntime(t *testing.T) {
	testSelectionToggle(t, "advance-after-select", "advance_after_select", "選字後游標移到下一個字", "off")
}

func TestAutoCandidatesContractReportsPendingAndUnknownRuntime(t *testing.T) {
	testSelectionToggle(t, "auto-candidates", "auto_candidates", "組字時自動顯示候選", "off")
}

func TestRightAcceptsRewriteContractReportsPendingAndUnknownRuntime(t *testing.T) {
	testSelectionToggle(t, "right-accepts-rewrite", "right_accepts_rewrite", "→ 也接受改字建議", "off")
}

func TestChineseCompletionContractReportsPendingAndUnknownRuntime(t *testing.T) {
	testSelectionToggle(t, "chinese-completion", "chinese_completion", "顯示中文補全提示", "on")
}

func testSelectionToggle(t *testing.T, key, field, label, defaultValue string) {
	t.Helper()
	base := t.TempDir()
	writeSettings(t, base, `{"`+field+`":true}`)
	for _, tc := range []struct{ runtime, want string }{{"true", "on"}, {"false", "off"}, {"", ""}} {
		v, ok := runningValues(map[string]string{field: tc.runtime})[key]
		if v != tc.want || ok != (tc.runtime != "") {
			t.Fatalf("runtime %q: %q %v", tc.runtime, v, ok)
		}
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{field: tc.runtime}, true))
		it := item(t, doc, key)
		if it.Value != "on" || it.Pending != (tc.runtime == "false") || doc.PendingRestart != it.Pending || (it.Running != nil) != ok {
			t.Fatalf("pending contract: %+v", it)
		}
	}
	if o, err := parseSetArgs([]string{key, "on", "-apply", "-json"}); err != nil || len(o.pairs) != 1 || !o.apply {
		t.Fatalf("%+v %v", o, err)
	}
	for _, it := range settings.Default().Items() {
		if it.Key == key {
			if it.Value != defaultValue || it.Default != defaultValue || it.Label != label || it.Description == "" {
				t.Fatalf("UI contract: %+v", it)
			}
			return
		}
	}
	t.Fatalf("設定程式看不到「%s」的開關", label)
}
