//go:build zigen

package main

import "testing"

// 引擎回報的值和設定不同時，設定程式顯示還沒套用。
func TestZigenGuessCommitContract(t *testing.T) {
	isolatedHome(t)
	for reported, pending := range map[string]bool{"false": false, "true": true} {
		dial := modelStatusDial(map[string]string{"guess_auto_commit": reported}, true)
		if it := item(t, buildSettingsDoc(basePath(), dial), "guess-auto-commit"); it.Value != "off" || it.Pending != pending {
			t.Errorf("引擎回報 %s：%+v", reported, it)
		}
	}
	if o, err := parseSetArgs([]string{"guess-auto-commit", "on", "-apply"}); err != nil || len(o.pairs) != 1 {
		t.Errorf("%+v %v", o, err)
	}
	if values, ok := statusMap(basePath(), "", modelStatusDial(nil, true))["settings"].(map[string]any); !ok || values["guess_auto_commit"] != false {
		t.Errorf("status：%v", values["guess_auto_commit"])
	}
}
