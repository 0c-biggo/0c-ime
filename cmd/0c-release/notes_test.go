package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// notes-lint：認不得的平台前綴擋下並指出是哪一版的哪一項；認得的、LintFrom 以前的版本放行；兩種輸入格式都收。
func TestNotesLint(t *testing.T) {
	ok := `[{"version":"0.2.19","items":["更新頁會列出新版的內容。","Windows：工作列圖示換了。","Linux（IBus）：候選窗不再閃。","Windows、macOS：候選字再大一級。"]},
	        {"version":"0.2.5","items":["macOS 提供雙擊安裝的 .pkg：依畫面安裝即可。"]}]`
	if err := notesLint(nil, strings.NewReader(ok)); err != nil {
		t.Fatalf("不該擋下：%v", err)
	}
	if err := notesLint(nil, strings.NewReader(`{"schema":1,"changelog":`+ok+`}`)); err != nil {
		t.Fatalf("官網清單的格式也要收：%v", err)
	}
	bad := `[{"version":"未發布","items":["Linux 發行版套件：不再需要 python3。","沒問題的一項。"]},{"version":"0.2.19","items":["Intel Mac：快了一倍。"]}]`
	err := notesLint(nil, strings.NewReader(bad))
	if err == nil || !strings.Contains(err.Error(), "2 個項目") || !strings.Contains(err.Error(), "未發布") || !strings.Contains(err.Error(), "Linux 發行版套件") || !strings.Contains(err.Error(), "Intel Mac") || strings.Contains(err.Error(), "沒問題的一項") {
		t.Fatalf("要指出兩個項目：%v", err)
	}
	path := filepath.Join(t.TempDir(), "changelog.json")
	if err = os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = notesLint([]string{"-file", path}, strings.NewReader("")); err == nil {
		t.Fatal("-file 的內容也要檢查")
	}
	for _, text := range []string{"", "不是 JSON", `{"schema":1}`, `"字串"`} {
		if err = notesLint(nil, strings.NewReader(text)); err == nil || !strings.Contains(err.Error(), "不是公開摘要") {
			t.Errorf("%q 要回報格式不對：%v", text, err)
		}
	}
}
