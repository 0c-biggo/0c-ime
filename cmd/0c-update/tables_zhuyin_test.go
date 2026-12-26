//go:build !zigen

package main

import (
	"strings"
	"testing"
)

// 靈犀注音沒有使用者匯入的碼表（#463）：命令不存在，設定程式也不會列。
func TestTablesIsNotAZhuyinCommand(t *testing.T) {
	if err := run([]string{"tables"}); err == nil || err.Error() != "未知命令：tables" {
		t.Fatal(err)
	}
	if strings.Contains(usage(), "tables") || featuresOf().Tables {
		t.Fatal(usage())
	}
}
