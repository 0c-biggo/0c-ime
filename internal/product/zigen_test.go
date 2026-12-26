//go:build zigen

package product

import (
	"os"
	"strings"
	"testing"
)

// Fcitx5 外殼由登記檔的檔名得出引擎的種類與圖示（engine.cpp 的 kindOf、iconOf）；登記檔裡的名稱與圖示要和這裡一致。
func TestZigenFcitxFilesMatchInputMethods(t *testing.T) {
	for _, m := range InputMethods {
		if m.Fcitx != "0c-"+m.Kind || m.Icon != ID+"-"+m.Kind {
			t.Errorf("%s 的檔名 %s、圖示 %s 不照種類命名", m.Kind, m.Fcitx, m.Icon)
		}
		b, err := os.ReadFile("../../platforms/linux-fcitx5/" + m.Fcitx + ".conf")
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"Name=" + m.Name, "Name[zh_TW]=" + m.Name, "Icon=" + m.Icon, "Addon=" + ID} {
			if !strings.Contains(string(b), "\n"+line+"\n") {
				t.Errorf("%s.conf 沒有 %s", m.Fcitx, line)
			}
		}
		if _, err := os.Stat("../../platforms/linux-fcitx5/icons/" + m.Icon + ".svg"); err != nil {
			t.Error(err)
		}
	}
}
