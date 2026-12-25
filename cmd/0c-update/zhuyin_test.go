//go:build !zigen

package main

import (
	"strings"
	"testing"
)

// 靈犀注音沒有倉頡與速成（#433）：命令不存在，設定程式也不會列。
func TestInputMethodsIsNotAZhuyinCommand(t *testing.T) {
	if err := run([]string{"input-methods"}); err == nil || err.Error() != "未知命令：input-methods" {
		t.Fatal(err)
	}
	if strings.Contains(usage(), "input-methods") || !strings.Contains(usage(), "|vocab|api|personal|open-settings|") {
		t.Fatal(usage())
	}
	f := buildSettingsDoc(t.TempDir(), noEngine).Features
	if f.InputMethods || !f.Models || !f.Profiles || !f.Vocab {
		t.Fatalf("%+v", f)
	}
}
