//go:build zigen

package main

import "testing"

// 引擎回報的間隔換成設定值，設定程式才知道有沒有待套用的變更。
func TestZigenDoubleBackspaceRunning(t *testing.T) {
	for reported, want := range map[string]string{"0": "off", "130": "130"} {
		if got := runningValues(map[string]string{"double_backspace_ms": reported})["double-backspace"]; got != want {
			t.Errorf("回報 %q 讀成 %q", reported, got)
		}
	}
	if v, ok := runningValues(map[string]string{})["double-backspace"]; ok {
		t.Errorf("舊引擎沒有回報，讀成 %q", v)
	}
}
