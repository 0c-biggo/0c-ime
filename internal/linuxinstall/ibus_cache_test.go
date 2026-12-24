//go:build linux

package linuxinstall

import (
	"os"
	"path/filepath"
	"testing"
)

// #456：移除靈犀時要一併移除 0c-ibus 加在 IBus 服務上的設定，使用者自己的設定不動。
func TestIBusUnregisterRemovesCacheDropIns(t *testing.T) {
	home := t.TempDir()
	write := func(relative, content string) string {
		p := filepath.Join(home, relative)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write(ibusComponent, "<component>"+ibusComponentName+"</component>")
	ours := write(".config/systemd/user/"+ibusUnits[0]+".d/0c-ibus.conf", "# 0c-ibus：說明\n[Service]\n")
	theirs := write(".config/systemd/user/"+ibusUnits[1]+".d/0c-ibus.conf", "[Service]\n")
	if ok, err := ibusUnregister(home); err != nil || !ok {
		t.Fatalf("ibusUnregister = %v, %v", ok, err)
	}
	if _, err := os.Stat(filepath.Dir(ours)); !os.IsNotExist(err) {
		t.Errorf("我們的設定沒有移除：%v", err)
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Errorf("移除了別人的設定：%v", err)
	}
}
